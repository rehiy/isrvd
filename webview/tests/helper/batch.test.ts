import { describe, expect, it, vi } from 'vitest'

import { runInBatches } from '@/helper/batch'

/** 记录并发峰值与调用顺序，用于断言分批策略 */
const createTracker = () => {
    let inFlight = 0
    let peak = 0
    const started: number[] = []
    const run = async (item: number) => {
        started.push(item)
        inFlight++
        peak = Math.max(peak, inFlight)
        await Promise.resolve()
        inFlight--
    }
    return { run, started, peak: () => peak }
}

describe('runInBatches', () => {
    it('对空列表不调用任何任务', async () => {
        const run = vi.fn()
        await runInBatches([], 5, run)
        expect(run).not.toHaveBeenCalled()
    })

    it('任务数与并发上限相等时分一批', async () => {
        const t = createTracker()
        await runInBatches([1, 2, 3, 4, 5], 5, t.run)
        expect(t.started).toEqual([1, 2, 3, 4, 5])
        expect(t.peak()).toBe(5)
    })

    it('超过上限时按上限分批，且同批任务在同一轮次内一起启动', async () => {
        const t = createTracker()
        await runInBatches([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12], 5, t.run)
        expect(t.started).toEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12])
        expect(t.peak()).toBe(5)
    })

    it('上一批完成后才启动下一批', async () => {
        const events: string[] = []
        const run = async (item: number) => {
            events.push(`start-${item}`)
            await Promise.resolve()
            events.push(`end-${item}`)
        }
        await runInBatches([1, 2, 3], 2, run)
        expect(events).toEqual(['start-1', 'start-2', 'end-1', 'end-2', 'start-3', 'end-3'])
    })

    it('并发上限大于任务数时一批跑完', async () => {
        const t = createTracker()
        await runInBatches([1, 2], 10, t.run)
        expect(t.started).toEqual([1, 2])
        expect(t.peak()).toBe(2)
    })

    it.each([0, -1, Number.NaN])('非法上限 %j 退化为串行', async size => {
        const t = createTracker()
        await runInBatches([1, 2, 3], size, t.run)
        expect(t.started).toEqual([1, 2, 3])
        expect(t.peak()).toBe(1)
    })

    it('任务失败时向上抛出并终止后续批次', async () => {
        const started: number[] = []
        const run = async (item: number) => {
            started.push(item)
            if (item === 2) {
                throw new Error(`failed ${item}`)
            }
        }
        await expect(runInBatches([1, 2, 3, 4, 5, 6], 2, run)).rejects.toThrow('failed 2')
        expect(started).toEqual([1, 2])
    })

    it('支持同步任务', async () => {
        const seen: number[] = []
        await runInBatches([1, 2, 3], 2, item => {
            seen.push(item)
        })
        expect(seen).toEqual([1, 2, 3])
    })
})
