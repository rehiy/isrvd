import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { expect, it, vi } from 'vitest'

import api from '@/service/api'
import Monitor from '@/views/local/monitor.vue'

vi.mock('@/service/api', () => ({ default: { monitorHostInspect: vi.fn() } }))

it.each([true, false])('renders the first monitor response and merges timestamps, history first = %s', async historyFirst => {
    const history = { ts: 1, data: { value: 'saved' } }
    const realtime = { ts: 2, data: { value: 'live' } }
    const pending: (() => void)[] = []
    const inspect = vi.mocked(api.monitorHostInspect).mockReset().mockImplementation(({ since }) =>
        new Promise(resolve => pending.push(() => resolve({
            payload: since ? [history] : realtime,
        } as never))))
    const samples: number[] = []
    const chart = {
        template: '<div />',
        methods: {
            clearData: () => { samples.length = 0 },
            pushData: (_data: unknown, ts: number) => { samples.push(ts) },
            flushCharts: vi.fn(),
        },
    }
    const other = { ...chart, methods: { clearData: vi.fn(), pushData: vi.fn(), flushCharts: vi.fn() } }
    const wrapper = mount(Monitor, {
        global: {
            plugins: [createPinia()], mocks: { $t: (key: string) => key },
            stubs: { SystemCpuMem: chart, SystemGpu: other, SystemDisk: other, SystemNetwork: other, SystemGo: other },
        },
    })
    try {
        expect(inspect).toHaveBeenCalledTimes(2)
        pending[historyFirst ? 0 : 1]()
        await flushPromises()
        expect(samples).toEqual(historyFirst ? [1] : [2])
        expect(wrapper.vm.ready).toBe(true)
        expect(chart.methods.flushCharts).toHaveBeenCalled()
        pending[historyFirst ? 1 : 0]()
        await flushPromises()
        expect(samples).toEqual([1, 2])

        const first = wrapper.vm.switchTimeRange(3600)
        expect(samples).toEqual([1, 2])
        const last = wrapper.vm.switchTimeRange(21600)
        expect(inspect.mock.calls[2][1]?.aborted).toBe(true)
        pending[2]()
        pending[3]()
        await first
        expect(samples).toEqual([1, 2])
        pending[4]()
        pending[5]()
        await last
        expect(wrapper.vm.loading).toBe(false)
        expect(samples).toEqual([1, 2])
    } finally {
        wrapper.unmount()
    }
})
