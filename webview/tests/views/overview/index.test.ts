import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/stores', () => ({
    usePortal: () => ({
        initialized: true,
        hasPerm: (key: string) => [
            'GET /api/docker/info', 'GET /api/monitor/host', 'GET /api/node/nodes',
            'GET /api/docker/containers', 'GET /api/monitor/containers',
            'GET /api/apisix/routes', 'GET /api/apisix/consumers', 'GET /api/caddy/info',
        ].includes(key)
    })
}))

vi.mock('@/service/api', () => ({
    default: {
        apisixRouteList: vi.fn(), apisixConsumerList: vi.fn(), caddyInfoInspect: vi.fn(),
        dockerInfo: vi.fn(), dockerContainerList: vi.fn(), dockerUnhealthyContainers: vi.fn(), monitorContainerSnapshotInspect: vi.fn(),
    }
}))

import api from '@/service/api'
import Overview from '@/views/overview/index.vue'

describe('views/overview', () => {
    it('waits for the container list but not background node samples, container health or metrics', async () => {
        type ListResult = Awaited<ReturnType<typeof api.dockerContainerList>>
        let finishList!: (result: ListResult) => void
        const list = vi.mocked(api.dockerContainerList)
            .mockReturnValueOnce(new Promise(resolve => { finishList = resolve }))
            .mockResolvedValue({ success: true, payload: [] })
        const health = vi.mocked(api.dockerUnhealthyContainers).mockImplementation(() => new Promise(() => {}))
        const metrics = vi.mocked(api.monitorContainerSnapshotInspect).mockImplementation(() => new Promise(() => {}))
        let reject!: (reason: Error) => void
        const pending = new Promise<void>((_, fail) => { reject = fail })
        const load = vi.fn().mockReturnValueOnce(pending).mockResolvedValue(undefined)
        const sample = vi.fn(() => new Promise<void>(() => {}))
        const wrapper = mount(Overview, {
            global: {
                mocks: { $t: (key: string) => key },
                stubs: {
                    DockerOverview: { template: '<div />', methods: { load } },
                    SystemOverview: { template: '<div><slot name="summary" :reading="null" :network="null" /></div>', methods: { load: vi.fn() } },
                    NodeResources: { template: '<div />', methods: { load: sample } }
                }
            }
        })
        try {
            const desktop = wrapper.get<HTMLButtonElement>('.toolbar-desktop button.btn-secondary')
            const mobile = wrapper.get<HTMLButtonElement>('.toolbar-mobile button[title="刷新"]')
            await desktop.trigger('click')
            expect(load).toHaveBeenCalledOnce()
            expect(sample).toHaveBeenCalledOnce()
            expect(list).toHaveBeenCalledOnce()
            expect(desktop.element.disabled && mobile.element.disabled).toBe(true)
            expect(desktop.attributes('aria-busy')).toBe('true')
            expect(mobile.attributes('aria-busy')).toBe('true')
            expect(desktop.text()).toBe('刷新')
            expect(mobile.attributes('title')).toBe('刷新')
            await mobile.trigger('click')
            expect(load).toHaveBeenCalledOnce()
            reject(new Error('request failed'))
            await flushPromises()
            expect(desktop.element.disabled && mobile.element.disabled).toBe(true)
            expect(health).not.toHaveBeenCalled()
            expect(metrics).not.toHaveBeenCalled()
            finishList({ success: true, payload: [{ id: 'app', name: 'app', image: 'app', state: 'running', status: 'Up', ports: [], created: 0 }] })
            await flushPromises()
            expect(health).toHaveBeenCalledOnce()
            expect(metrics).toHaveBeenCalledOnce()
            expect(desktop.element.disabled || mobile.element.disabled).toBe(false)
            await mobile.trigger('click')
            expect(load).toHaveBeenCalledTimes(2)
            expect(list).toHaveBeenCalledTimes(2)
        } finally {
            wrapper.unmount()
        }
    })

    it('joins in-flight overview reads and releases both buttons when APISIX reaches its deadline', async () => {
        const deadline = new AbortController()
        const timeout = vi.spyOn(AbortSignal, 'timeout').mockReturnValue(deadline.signal)
        const routes = vi.mocked(api.apisixRouteList).mockRejectedValue(new Error('routes failed'))
        const consumers = vi.mocked(api.apisixConsumerList).mockImplementation(signal => new Promise((_, reject) => {
            signal?.addEventListener('abort', () => reject(signal.reason), { once: true })
        }))
        const docker = vi.mocked(api.dockerInfo).mockResolvedValue({ success: true })
        const caddy = vi.mocked(api.caddyInfoInspect).mockResolvedValue({ success: true })
        vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: [] })
        const wrapper = mount(Overview, {
            global: {
                mocks: { $t: (key: string) => key },
                stubs: { SystemOverview: { template: '<div />', methods: { load: vi.fn() } } }
            }
        })
        try {
            const desktop = wrapper.get<HTMLButtonElement>('.toolbar-desktop button.btn-secondary')
            const mobile = wrapper.get<HTMLButtonElement>('.toolbar-mobile button[title="刷新"]')
            await desktop.trigger('click')
            expect(timeout).toHaveBeenCalledWith(10_000)
            expect(routes).toHaveBeenCalledExactlyOnceWith(deadline.signal)
            expect(consumers).toHaveBeenCalledExactlyOnceWith(deadline.signal)
            expect(docker).toHaveBeenCalledOnce()
            expect(caddy).toHaveBeenCalledOnce()
            await flushPromises()
            expect(desktop.element.disabled && mobile.element.disabled).toBe(true)
            deadline.abort(new Error('deadline'))
            await flushPromises()
            expect(desktop.element.disabled || mobile.element.disabled).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })
})
