import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixRoute } from '@/service/types'

import CodeEditor from '@/component/code-editor.vue'
import ConsumerEditModal from '@/views/apisix/widget/consumer-edit-modal.vue'
import PluginConfigPanel from '@/views/apisix/widget/plugin-config-panel.vue'
import RouteEditModal from '@/views/apisix/widget/route-edit-modal.vue'
import UpstreamEditModal from '@/views/apisix/widget/upstream-edit-modal.vue'
import UpstreamHostFields from '@/views/apisix/widget/upstream-host-fields.vue'
import WhitelistEditModal from '@/views/apisix/widget/whitelist-edit-modal.vue'
import { clearUpstreamTargetCache } from '@/helper/upstream-targets'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({
    default: {
        apisixPluginConfigList: vi.fn(),
        apisixPluginList: vi.fn(),
        apisixRouteInspect: vi.fn(),
        apisixRouteUpdate: vi.fn(),
        apisixConsumerList: vi.fn(),
        apisixWhitelistCreate: vi.fn(),
        apisixUpstreamList: vi.fn(),
        dockerContainerList: vi.fn(),
        dockerNetworkList: vi.fn(),
        swarmServiceList: vi.fn(),
        nodeContainerList: vi.fn(),
        nodeNetworkList: vi.fn(),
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
            await wrapper.get('button[aria-label="取消"]').trigger('click')
            await flushPromises()

            await wrapper.vm.show(null, [route])
            await flushPromises()
            await wrapper.get('button.option-card:nth-child(2)').trigger('click')
            expect(wrapper.text()).not.toContain('First upstream')
            const pluginToggle = wrapper.get('button[aria-controls$="-plugins"]')
            expect(pluginToggle.attributes('aria-expanded')).toBe('false')
            await pluginToggle.trigger('click')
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

    it('shows inline upstream settings only in the inline mode without losing edits when switching', async () => {
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            await wrapper.vm.show(null, [])
            await wrapper.get('button[aria-controls$="-advanced"]').trigger('click')
            const card = (position: number) => wrapper.get(`button.option-card:nth-child(${position})`)
            const advanced = () => wrapper.get('[id$="-advanced"]')
            const hostMode = 'select:has(option[value="rewrite"])'
            const connectTimeout = 'fieldset label:first-of-type input'
            expect(card(1).attributes('aria-pressed')).toBe('true')
            expect(card(1).get('.option-card-icon').classes()).toContain('bg-indigo-100')
            expect(wrapper.findAll('.form-help').map(help => help.text())).toContain('例如：Host 填写 127.0.0.1 或 nginx，Port 填写 8080；直接输入模式仅提交一个上游节点；如需多节点负载均衡，请先在「上游管理」中创建后再引用')
            expect(advanced().text()).toContain('HTTPS 回源')
            expect(advanced().get('fieldset legend').classes()).toContain('sr-only')
            const priority = advanced().get('input[type="number"]')
            const priorityHelp = advanced().get(`#${priority.attributes('aria-describedby')}`)
            const hostFields = wrapper.getComponent(UpstreamHostFields)
            expect(priorityHelp.text()).toBe('多个路由同时匹配时，数值越大越优先，默认为 0')
            expect(priorityHelp.element.parentElement?.nextElementSibling).toBe(hostFields.element)
            expect(hostFields.classes()).not.toContain('form-grid-sm')
            const timeouts = advanced().get('fieldset').element
            const switches = advanced().findAll('[role="switch"]')
            expect(switches.map(toggle => toggle.attributes('aria-label'))).toEqual(['WebSocket 代理', 'HTTPS 回源'])
            for (const toggle of switches) {
                expect(timeouts.compareDocumentPosition(toggle.element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
            }
            await advanced().get(hostMode).setValue('rewrite')
            expect(hostFields.classes()).toContain('form-grid-sm')
            await hostFields.get('input[placeholder="例如：backend.example.com"]').setValue('backend.example.com')
            await advanced().get(hostMode).setValue('node')
            expect(hostFields.classes()).not.toContain('form-grid-sm')
            expect(hostFields.find('input').exists()).toBe(false)
            await advanced().get(hostMode).setValue('rewrite')
            await advanced().get(connectTimeout).setValue('3')

            await card(3).trigger('click')
            expect(card(3).attributes('aria-pressed')).toBe('true')
            expect(card(3).get('.option-card-icon').classes()).toContain('bg-slate-200')
            expect(advanced().find(hostMode).exists()).toBe(false)
            expect(advanced().text()).not.toContain('HTTPS 回源')
            expect(advanced().text()).toContain('WebSocket 代理')
            await card(2).trigger('click')
            expect(card(2).get('.option-card-icon').classes()).toContain('bg-emerald-100')
            expect(wrapper.findAll('.form-help').map(help => help.text())).toContain('回源协议、Host 传递和超时由引用的上游对象管理')
            expect(advanced().find(connectTimeout).exists()).toBe(false)

            await card(1).trigger('click')
            expect(card(1).attributes('aria-pressed')).toBe('true')
            expect(advanced().get<HTMLSelectElement>(hostMode).element.value).toBe('rewrite')
            expect(advanced().get<HTMLInputElement>('input[placeholder="例如：backend.example.com"]').element.value).toBe('backend.example.com')
            expect(advanced().get<HTMLInputElement>(connectTimeout).element.value).toBe('3')
        } finally {
            wrapper.unmount()
        }
    })

    it.each([
        { read: '10', expected: { connect: 3, send: 5, read: 10 } },
        { read: '', expected: undefined },
    ])('edits or clears the route override without changing the inline upstream (read: $read)', async ({ read, expected }) => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(perm => perm === 'GET /api/apisix/route/:id')
        const notify = vi.spyOn(portal, 'showNotification').mockImplementation(() => {})
        const route: ApisixRoute = {
            id: 'example', name: 'Sample route', uri: '/api/*', status: 1, priority: 0, enable_websocket: false,
            upstream: { nodes: { 'backend:80': 1 }, timeout: { connect: 7, send: 8, read: 9 } },
            timeout: { connect: 3, send: 5, read: 1 },
        }
        vi.spyOn(api, 'apisixRouteInspect').mockResolvedValue({ success: true, payload: route })
        const update = vi.spyOn(api, 'apisixRouteUpdate').mockResolvedValue({ success: true })
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            await wrapper.vm.show(route, [])
            await flushPromises()
            await wrapper.get('button[aria-controls$="-advanced"]').trigger('click')
            const fields = wrapper.get('[id$="-advanced"] fieldset')
            expect(fields.get('legend').text()).toBe('路由级超时（秒）')
            const inputs = fields.findAll<HTMLInputElement>('input')
            expect(inputs.map(input => input.element.value)).toEqual(['3', '5', '1'])
            const confirm = wrapper.get('button.btn-indigo[aria-busy]')
            await inputs[2].setValue('')
            await confirm.trigger('click')
            expect(update).not.toHaveBeenCalled()
            expect(notify).toHaveBeenCalledWith('error', '请将三个路由级超时都填为正整数，或全部留空。')
            if (read === '') {
                await inputs[0].setValue('')
                await inputs[1].setValue('')
            }
            await inputs[2].setValue(read)
            await confirm.trigger('click')
            await flushPromises()
            expect(update).toHaveBeenCalledTimes(1)
            const [id, payload] = update.mock.calls[0]
            expect(id).toBe(route.id)
            expect(payload.upstream).toEqual(route.upstream)
            if (expected) {
                expect(payload.timeout).toEqual(expected)
            } else {
                expect(payload).not.toHaveProperty('timeout')
            }
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('summarizes collapsed settings, restores invalid plugin drafts and preserves route data on save', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(perm => perm === 'GET /api/apisix/route/:id')
        vi.spyOn(portal, 'showNotification').mockImplementation(() => {})
        const route: ApisixRoute = {
            id: 'example', name: 'Sample route', desc: 'Primary API', uri: '/api/*', host: 'example.com',
            status: 1, priority: 10, enable_websocket: true, plugin_config_id: 'preset', plugins: { cors: {} },
            upstream_id: 'upstream-1', timeout: { connect: 3, send: 5, read: 10 },
        }
        vi.spyOn(api, 'apisixRouteInspect').mockResolvedValue({ success: true, payload: route })
        const update = vi.spyOn(api, 'apisixRouteUpdate').mockResolvedValue({ success: true })
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            await wrapper.vm.show(route, [])
            await flushPromises()
            const plugins = wrapper.get('button[aria-controls$="-plugins"]')
            const advanced = wrapper.get('button[aria-controls$="-advanced"]')
            expect(plugins.attributes('aria-expanded')).toBe('false')
            expect(plugins.text()).toContain('preset · cors')
            expect(advanced.attributes('aria-expanded')).toBe('false')
            expect(advanced.text()).toContain('优先级: 10')
            expect(wrapper.get('button.option-card[aria-pressed="true"]').attributes('aria-label')).toBe('引用已有上游')
            const description = wrapper.get<HTMLTextAreaElement>('textarea:not(.font-mono)')
            expect(description.isVisible()).toBe(true)
            expect(description.element.value).toBe('Primary API')
            const editor = wrapper.getComponent(CodeEditor)
            expect(editor.isVisible()).toBe(false)

            await plugins.trigger('click')
            expect(wrapper.get('[id$="-plugins"]').find('hr').exists()).toBe(false)
            editor.vm.$emit('update:modelValue', '{')
            await plugins.trigger('click')
            await wrapper.get('button.btn-indigo[aria-busy]').trigger('click')
            expect(update).not.toHaveBeenCalled()
            expect(plugins.attributes('aria-expanded')).toBe('true')
            expect(editor.props()).toMatchObject({ modelValue: '{' })

            editor.vm.$emit('update:modelValue', '{"cors":{}}')
            await plugins.trigger('click')
            await wrapper.get('button.btn-indigo[aria-busy]').trigger('click')
            await flushPromises()
            const { id, ...payload } = route
            expect(update).toHaveBeenCalledExactlyOnceWith(id, payload)
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('uses the selected node’s port for a same-name host in both APISIX editors', async () => {
        clearUpstreamTargetCache()
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockReturnValue(true)
        portal.nodes = [
            { id: 'node-b-12345', name: '节点 B', status: 'active', hostname: 'host-b', os: 'linux', arch: 'amd64', createdAt: '', online: true, latency: 5, negotiated: true },
        ]
        vi.spyOn(api, 'apisixPluginConfigList').mockResolvedValue({ success: true, payload: [] })
        vi.spyOn(api, 'apisixUpstreamList').mockResolvedValue({ success: true, payload: [] })
        vi.spyOn(api, 'apisixPluginList').mockResolvedValue({ success: true, payload: {} })
        vi.spyOn(api, 'dockerContainerList').mockResolvedValue({
            success: true,
            payload: [{ id: 'l1', name: 'compose-api', image: 'api:2', state: 'running', status: 'Up', ports: ['9090/tcp'], networks: ['sdnet'], created: 1 }],
        })
        vi.spyOn(api, 'dockerNetworkList').mockResolvedValue({
            success: true,
            payload: [{ id: 'ov-shared', name: 'sdnet', driver: 'overlay', subnet: '10.0.1.0/24', scope: 'swarm' }],
        })
        vi.spyOn(api, 'swarmServiceList').mockResolvedValue({ success: true, payload: [] })
        vi.spyOn(api, 'nodeContainerList').mockResolvedValue({
            success: true,
            payload: [
                { id: 'r1', name: 'compose-api', image: 'api:1', state: 'running', status: 'Up', ports: ['8080:3000/tcp'], networks: ['sdnet'], created: 1 },
                { id: 'r2', name: 'standby', image: 'api:1', state: 'running', status: 'Up', ports: [], networks: ['sdnet'], created: 1 },
            ],
        })
        vi.spyOn(api, 'nodeNetworkList').mockResolvedValue({
            success: true,
            payload: [{ id: 'ov-shared', name: 'sdnet', driver: 'overlay', subnet: '10.0.1.0/24', scope: 'swarm' }],
        })

        const routeWrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            await routeWrapper.vm.show(null, [])
            await flushPromises()
            await routeWrapper.get('input[role="combobox"]').trigger('focus')
            await routeWrapper.get('button[title="节点 B"]').trigger('click')
            await routeWrapper.get('button.select-item-primary').trigger('click')
            expect(routeWrapper.get<HTMLInputElement>('input[role="combobox"]').element.value).toBe('compose-api')
            expect(routeWrapper.get<HTMLSelectElement>('select.input').element.value).toBe('3000')
            await routeWrapper.get('input[role="combobox"]').trigger('focus')
            await routeWrapper.get('[title="standby"]').trigger('click')
            expect(routeWrapper.get<HTMLInputElement>('input[placeholder="请输入端口"]').element.value).toBe('')
        } finally {
            routeWrapper.unmount()
        }

        const upstreamWrapper = mount(UpstreamEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await upstreamWrapper.vm.show(null)
            await flushPromises()
            await upstreamWrapper.get('input[role="combobox"]').trigger('focus')
            await upstreamWrapper.get('button[title="节点 B"]').trigger('click')
            await upstreamWrapper.get('button.select-item-primary').trigger('click')
            expect(upstreamWrapper.get<HTMLInputElement>('input[role="combobox"]').element.value).toBe('compose-api')
            const portSelect = upstreamWrapper.findAll<HTMLSelectElement>('select.input').find(s => s.element.value === '3000')
            expect(portSelect).toBeDefined()
            await upstreamWrapper.get('input[role="combobox"]').setValue('')
            expect(upstreamWrapper.get<HTMLInputElement>('input[placeholder="请输入端口"]').element.value).toBe('')
        } finally {
            upstreamWrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
