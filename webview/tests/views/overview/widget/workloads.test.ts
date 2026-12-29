import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'
import api from '@/service/api'
import Workloads from '@/views/overview/widget/workloads.vue'

vi.mock('@/service/api', () => ({ default: {
    dockerContainerList: vi.fn(), dockerUnhealthyContainers: vi.fn(),
    monitorContainerSnapshotInspect: vi.fn(), monitorContainerSample: vi.fn(),
} }))

afterEach(() => {
    vi.useRealTimers()
    vi.resetAllMocks()
})

const containers = Array.from({ length: 64 }, (_, index) => ({
    id: 'id-' + index, name: 'worker-' + index, image: 'demo', state: 'running', status: '', ports: [], created: 0,
}))

function mountWorkloads() {
    const pinia = createPinia()
    vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
    vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: containers })
    vi.mocked(api.dockerUnhealthyContainers).mockResolvedValue({ success: true, payload: [] })
    return mount(Workloads, {
        global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { WorkloadTrend: true } },
    })
}

it('publishes partial readings and reaches the end of a slow queue across list refreshes', async () => {
    vi.useFakeTimers()
    vi.mocked(api.monitorContainerSnapshotInspect).mockResolvedValue({
        success: true, payload: { enabled: false, ts: 0, maxAgeSeconds: 0, samples: [] },
    })
    let active = 0
    let peak = 0
    const sample = vi.mocked(api.monitorContainerSample).mockImplementation(async id => {
        peak = Math.max(peak, ++active)
        await new Promise(resolve => setTimeout(resolve, 2000))
        active--
        return { success: true, payload: { ts: 1, data: { id, memory_stats: { usage: 1024 } } } }
    })
    const wrapper = mountWorkloads()
    try {
        await vi.advanceTimersByTimeAsync(5100)
        expect(wrapper.vm.sampledContainers.length).toBeGreaterThan(0)
        expect(wrapper.vm.totalMemory).toBeNull()
        await vi.advanceTimersByTimeAsync(27000)
        expect(api.dockerContainerList).toHaveBeenCalledTimes(2)
        expect(peak).toBe(4)
        expect(sample.mock.calls.map(([id]) => id)).toEqual(containers.map(item => item.id))
        expect(wrapper.vm.totalMemory).toBe(64 * 1024)
        expect(wrapper.vm.sampling).toBe(false)
    } finally {
        wrapper.unmount()
    }
})

it('uses saved samples without starting a live scan', async () => {
    vi.mocked(api.monitorContainerSnapshotInspect).mockResolvedValue({
        success: true, payload: { enabled: true, ts: 1, maxAgeSeconds: 60, samples: [{ id: 'id-0', ts: 1, memoryUsage: 512 }] },
    })
    const wrapper = mountWorkloads()
    try {
        await flushPromises()
        expect(wrapper.vm.sampledContainers).toHaveLength(1)
        expect(api.monitorContainerSample).not.toHaveBeenCalled()
    } finally {
        wrapper.unmount()
    }
})

it('cancels outstanding samples and drops pending results when no containers remain', async () => {
    vi.mocked(api.monitorContainerSnapshotInspect).mockResolvedValue({
        success: true, payload: { enabled: false, ts: 0, maxAgeSeconds: 0, samples: [] },
    })
    const sample = vi.mocked(api.monitorContainerSample).mockImplementation((_id, signal) => new Promise(resolve => {
        signal.addEventListener('abort', () => resolve({ success: true, payload: { ts: 1, data: {} } }))
    }))
    const wrapper = mountWorkloads()
    try {
        await flushPromises()
        expect(sample).toHaveBeenCalledTimes(4)
        vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: [] })
        await wrapper.vm.load()
        await flushPromises()
        expect(sample.mock.calls[0][1].aborted).toBe(true)
        expect(wrapper.vm.sampling).toBe(false)
        expect(wrapper.vm.readings.size).toBe(0)
    } finally {
        wrapper.unmount()
    }
})
