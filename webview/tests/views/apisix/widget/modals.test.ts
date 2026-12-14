import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixRoute } from '@/service/types'

import ConsumerEditModal from '@/views/apisix/widget/consumer-edit-modal.vue'
import PluginConfigPanel from '@/views/apisix/widget/plugin-config-panel.vue'
import RouteEditModal from '@/views/apisix/widget/route-edit-modal.vue'
import UpstreamHostFields from '@/views/apisix/widget/upstream-host-fields.vue'
import WhitelistEditModal from '@/views/apisix/widget/whitelist-edit-modal.vue'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({
    default: {
        apisixPluginConfigList: vi.fn(),
        apisixPluginList: vi.fn(),
        apisixRouteInspect: vi.fn(),
        apisixConsumerList: vi.fn(),
        apisixWhitelistCreate: vi.fn(),
        apisixUpstreamList: vi.fn(),
        dockerContainerList: vi.fn(),
    },
}))

describe('views/apisix/widget', () => {
    it('exports APISIX edit widgets', () => {
        expectVueComponents([ConsumerEditModal, RouteEditModal, UpstreamHostFields, WhitelistEditModal])
    })

    it('keeps the whitelist action and selection stable during submission', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        vi.spyOn(api, 'apisixConsumerList').mockResolvedValue({ success: true, payload: [] })
        let finish!: (value: Awaited<ReturnType<typeof api.apisixWhitelistCreate>>) => void
        const submit = vi.spyOn(api, 'apisixWhitelistCreate').mockReturnValue(new Promise(resolve => { finish = resolve }))
        const wrapper = mount(WhitelistEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await wrapper.vm.show({ id: 'sample', name: 'Sample', status: 1, priority: 0, enable_websocket: false, consumers: ['alice'] })
            const button = wrapper.get<HTMLButtonElement>('button[aria-busy]')
            expect(button.text()).toBe('保存')
            await button.trigger('click')
            await flushPromises()
            expect(wrapper.get('fieldset').attributes('disabled')).toBeDefined()
            const busyButton = wrapper.get<HTMLButtonElement>('button.btn-amber[aria-busy]')
            expect(busyButton.text()).toBe('保存')
            expect(busyButton.attributes('aria-busy')).toBe('true')
            expect(busyButton.find('.fa-spinner').exists()).toBe(true)
            await busyButton.trigger('click')
            expect(submit).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ consumers: ['alice'] }))
            finish({ success: true })
            await flushPromises()
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('ignores plugin import responses after switching or clearing the source route', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const route: ApisixRoute = { id: 'first', name: 'First', status: 1, priority: 0, enable_websocket: false }
        const second = { ...route, id: 'second', name: 'Second' }
        type RouteResult = Awaited<ReturnType<typeof api.apisixRouteInspect>>
        let finishFirst!: (value: RouteResult) => void
        let finishSecond!: (value: RouteResult) => void
        vi.spyOn(api, 'apisixRouteInspect')
            .mockReturnValueOnce(new Promise(resolve => { finishFirst = resolve }))
            .mockReturnValueOnce(new Promise(resolve => { finishSecond = resolve }))
        const wrapper = mount(PluginConfigPanel, {
            props: { showImport: true, routes: [route, second] },
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { CodeEditor: true } },
        })
        try {
            await wrapper.get('button.btn-panel-toggle').trigger('click')
            const source = wrapper.get('select')
            await source.setValue(route.id)
            await source.setValue(second.id)
            finishFirst({ success: true, payload: { ...route, plugins: { cors: {} } } })
            await flushPromises()
            expect(wrapper.text()).toContain('加载中...')
            expect(wrapper.text()).not.toContain('cors')

            await source.setValue('')
            expect(wrapper.text()).not.toContain('加载中...')
            finishSecond({ success: true, payload: { ...second, plugins: { 'limit-count': {} } } })
            await flushPromises()
            expect(wrapper.text()).not.toContain('limit-count')
            expect(wrapper.emitted('update:plugins')).toBeUndefined()
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('loads only authorized route editor lists and clears a failed list without losing other results', async () => {
        const pinia = createPinia()
        const permissions = new Set(['GET /api/apisix/routes', 'GET /api/apisix/upstreams', 'GET /api/apisix/plugins'])
        vi.spyOn(usePortal(pinia), 'hasPerm').mockImplementation(perm => permissions.has(perm))
        const route: ApisixRoute = { id: 'example', name: 'Example route', status: 1, priority: 0, enable_websocket: false }
        const upstreams = vi.spyOn(api, 'apisixUpstreamList')
            .mockResolvedValueOnce({ success: true, payload: [{ id: 'up-1', name: 'First upstream', type: 'roundrobin' }] })
            .mockRejectedValueOnce(new Error('upstream list failed'))
        const plugins = vi.spyOn(api, 'apisixPluginList')
            .mockResolvedValueOnce({ success: true, payload: { cors: { schema: {} } } })
            .mockResolvedValueOnce({ success: true, payload: { 'limit-count': { schema: {} } } })
        const pluginConfigs = vi.spyOn(api, 'apisixPluginConfigList').mockResolvedValue({ success: true, payload: [] })
        const containers = vi.spyOn(api, 'dockerContainerList').mockResolvedValue({ success: true, payload: [] })
        const inspect = vi.spyOn(api, 'apisixRouteInspect').mockResolvedValue({ success: true, payload: route })
        const wrapper = mount(RouteEditModal, {
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string) => key },
                stubs: { Teleport: true, CodeEditor: true },
            },
        })
        try {
            await wrapper.vm.show(route, [route])
            expect(inspect).not.toHaveBeenCalled()
            expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

            await wrapper.vm.show(null, [route])
            await flushPromises()
            expect(pluginConfigs).not.toHaveBeenCalled()
            expect(containers).not.toHaveBeenCalled()
            expect(wrapper.text()).not.toContain('从路由导入')
            await wrapper.get('button.option-card:nth-child(2)').trigger('click')
            expect(wrapper.text()).toContain('First upstream')
            await wrapper.get('button[aria-label="关闭"]').trigger('click')
            await flushPromises()

            await wrapper.vm.show(null, [route])
            await flushPromises()
            await wrapper.get('button.option-card:nth-child(2)').trigger('click')
            expect(wrapper.text()).not.toContain('First upstream')
            await wrapper.get('button.btn-panel-toggle').trigger('click')
            expect(wrapper.text()).toContain('limit-count')
            expect(wrapper.text()).not.toContain('cors')
            expect(upstreams).toHaveBeenCalledTimes(2)
            expect(plugins).toHaveBeenCalledTimes(2)
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
