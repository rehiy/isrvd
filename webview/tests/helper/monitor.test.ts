import { describe, expect, it, vi } from 'vitest'
import type { MonitorContainerRecord } from '@/service/types'

import {
    appendMonitorPoint, containerHistoryValues, containerResourceValues, formatMonitorBytes,
    hostCpuUsage, monitorCapacity, resourceMeterWidth, semanticColor, usageLevel, usagePercent
} from '@/helper/monitor'

const record = (data: unknown): MonitorContainerRecord => ({ ts: 1, data: data as MonitorContainerRecord['data'] })

const aggregated = {
    cpuPercent: 12.5, cpuCores: 4, memoryUsage: 1024, memoryLimit: 4096,
    networkRx: 3, networkTx: 4, blockRead: 5, blockWrite: 6
}

const nativeStats = {
    cpu_stats: { cpu_usage: { total_usage: 200, percpu_usage: [0, 0] }, system_cpu_usage: 1000, online_cpus: 2 },
    precpu_stats: { cpu_usage: { total_usage: 100 }, system_cpu_usage: 500 },
    memory_stats: { usage: 1000, limit: 2000, stats: { total_inactive_file: 100, inactive_file: 50 } },
    networks: { eth0: { rx_bytes: 10, tx_bytes: 20 }, eth1: { rx_bytes: 5 } },
    blkio_stats: { io_service_bytes_recursive: [{ op: 'Read', value: 7 }, { op: 'write', value: 9 }, { op: 'sync', value: 99 }] }
}

describe('containerResourceValues', () => {
    it('reads aggregated samples', () => {
        expect(containerResourceValues(record(aggregated))).toEqual({
            cpuPercent: 12.5, cpuCores: 4, memoryUsage: 1024, memoryLimit: 4096
        })
    })

    it('derives values from native docker stats', () => {
        expect(containerResourceValues(record(nativeStats))).toEqual({
            cpuPercent: 40, cpuCores: 2, memoryUsage: 900, memoryLimit: 2000
        })
    })

    it('falls back to inactive_file and percpu count', () => {
        const data = {
            cpu_stats: { cpu_usage: { total_usage: 200, percpu_usage: [0, 0, 0] }, system_cpu_usage: 1000 },
            precpu_stats: { cpu_usage: { total_usage: 100 }, system_cpu_usage: 500 },
            memory_stats: { usage: 100, stats: { inactive_file: 20 } }
        }
        const got = containerResourceValues(record(data))
        expect(got.cpuPercent).toBeCloseTo(60)
        expect(got.cpuCores).toBe(3)
        expect(got.memoryUsage).toBe(80)
        expect(got.memoryLimit).toBeNull()
    })

    it('returns null on invalid or regressed baselines', () => {
        const data = {
            cpu_stats: { cpu_usage: { total_usage: 50 }, system_cpu_usage: 1000 },
            precpu_stats: { cpu_usage: { total_usage: 100 }, system_cpu_usage: 500 },
            memory_stats: { usage: 10, stats: { total_inactive_file: 100 } }
        }
        const got = containerResourceValues(record(data))
        expect(got.cpuPercent).toBeNull()
        expect(got.memoryUsage).toBe(0)
    })
})

describe('containerHistoryValues', () => {
    it('returns aggregated samples unchanged', () => {
        expect(containerHistoryValues(record(aggregated))).toEqual(aggregated)
    })

    it('accumulates networks and blkio for native stats', () => {
        const got = containerHistoryValues(record(nativeStats))
        expect(got.cpuPercent).toBeCloseTo(40)
        expect(got.memoryPercent).toBeCloseTo(45)
        expect(got.networkRx).toBe(15)
        expect(got.networkTx).toBe(20)
        expect(got.blockRead).toBe(7)
        expect(got.blockWrite).toBe(9)
    })
})

describe('display helpers', () => {
    it('formats widths, bytes and percentages', () => {
        expect(resourceMeterWidth(120)).toBe('100%')
        expect(resourceMeterWidth(-1)).toBe('0%')
        expect(resourceMeterWidth(null)).toBe('0%')
        expect(formatMonitorBytes(0)).toBe('0 B')
        expect(formatMonitorBytes(2048)).toBe('2.0 KB')
        expect(formatMonitorBytes(-1, true)).toBe('0 B/s')
        expect(usagePercent(1, 3)).toBe(33.3)
        expect(usagePercent(1, 0)).toBe(0)
        expect(hostCpuUsage()).toBeNull()
        expect(hostCpuUsage({ cpuPercent: [10, 20] } as never)).toBe(15)
        expect(hostCpuUsage({ cpuPercent: [] } as never)).toBeNull()
        expect(monitorCapacity(1024, 2048)).toEqual({ percent: 50, detail: '1.0 KB / 2.0 KB' })
        expect(monitorCapacity(undefined, 2048)).toEqual({ percent: null, detail: '' })
    })

    it('maps usage levels to semantic colors', () => {
        expect(usageLevel(null)).toBe('normal')
        expect(usageLevel(69.9)).toBe('normal')
        expect(usageLevel(70)).toBe('warn')
        expect(usageLevel(90)).toBe('danger')
        expect(semanticColor(95)).toBe('text-red-500')
        expect(semanticColor(75)).toBe('text-amber-500')
        expect(semanticColor(10)).toBe('text-emerald-500')
    })
})

describe('appendMonitorPoint', () => {
    it('appends one point and trims entries outside the window', () => {
        const history = { ts: [1, 2, 3], labels: ['a', 'b', 'c'] }
        const appendValues = vi.fn()
        const trimValues = vi.fn()
        appendMonitorPoint(history, 20, 17, appendValues, trimValues)
        expect(history.ts).toEqual([3, 20])
        expect(history.labels).toHaveLength(2)
        expect(appendValues).toHaveBeenCalledOnce()
        expect(trimValues).toHaveBeenCalledWith(2)
    })

    it('keeps all points when no range is configured', () => {
        const history = { ts: [1, 2], labels: ['a', 'b'] }
        const trimValues = vi.fn()
        appendMonitorPoint(history, 100, 0, vi.fn(), trimValues)
        expect(history.ts).toEqual([1, 2, 100])
        expect(trimValues).not.toHaveBeenCalled()
    })
})
