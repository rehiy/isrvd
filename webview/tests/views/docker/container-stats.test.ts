import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'
import api from '@/service/api'
import type { DockerContainerStats } from '@/service/types'
import ContainerStats from '@/views/docker/container-stats.vue'

vi.mock('@/service/api', () => ({ default: {
    dockerContainerList: vi.fn(), monitorContainerHistory: vi.fn(), dockerContainerStats: vi.fn(),
} }))

it.each([true, false])('merges container history with the first live counters, history first = %s', async historyFirst => {
    const pinia = createPinia()
    vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
    const id = '123456789abc'
    const container = { id, name: 'test', state: 'running', image: 'demo', status: '', ports: [], created: 0 }
    vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: [container] })
    let history!: () => void
    let realtime!: () => void
    const inspect = vi.mocked(api.monitorContainerHistory).mockReset().mockImplementation(() => new Promise(resolve => {
        history = () => resolve({ success: true, payload: [
            { ts: 10, container_id: id, data: { networks: { eth0: { rx_bytes: 100 } } } },
            { ts: 15, container_id: id, data: { networks: { eth0: { rx_bytes: 0 } } } },
        ] })
    }))
    const live = vi.mocked(api.dockerContainerStats).mockReset().mockImplementation(() => new Promise(resolve => {
        realtime = () => resolve({ success: true, payload: {
            id, ts: 15, networkRx: 200, cpuPercent: 5, memoryPercent: 10, memoryUsage: 4, memoryLimit: 40,
        } as DockerContainerStats })
    }))
    const wrapper = mount(ContainerStats, {
        global: {
            plugins: [pinia], mocks: { $t: (key: string) => key, $route: { params: { id }, query: {} } },
            stubs: { ContainerTabs: true },
        },
    })
    vi.spyOn(wrapper.vm, 'initCharts').mockImplementation(() => {})
    try {
        await flushPromises()
        expect(inspect).toHaveBeenCalledOnce()
        expect(live).toHaveBeenCalledOnce()
        const first = historyFirst ? history : realtime
        const second = historyFirst ? realtime : history
        first()
        await flushPromises()
        if (!historyFirst) {
            expect(wrapper.vm.statsData?.networkRx).toBe(200)
        }
        second()
        await flushPromises()
        expect(wrapper.vm.netRxRate).toBe(20)
        expect(wrapper.vm.statsLoading).toBe(false)
    } finally {
        wrapper.unmount()
        expect(inspect.mock.calls[0][1]?.signal?.aborted).toBe(true)
        expect(live.mock.calls[0][1]?.aborted).toBe(true)
    }
})
