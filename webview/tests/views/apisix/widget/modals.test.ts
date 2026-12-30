import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixRoute } from '@/service/types'

import ConsumerEditModal from '@/views/apisix/widget/consumer-edit-modal.vue'
import PluginConfigPanel from '@/views/apisix/widget/plugin-config-panel.vue'
import RouteEditModal from '@/views/apisix/widget/route-edit-modal.vue'
import UpstreamEditModal from '@/views/apisix/widget/upstream-edit-modal.vue'
import UpstreamHostFields from '@/views/apisix/widget/upstream-host-fields.vue'
import WhitelistEditModal from '@/views/apisix/widget/whitelist-edit-modal.vue'
import { clearUpstreamTargetCache } from '@/helper/upstream-targets'
import { translate } from '@/locales'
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
        apisixUpstreamCreate: vi.fn(),
        apisixUpstreamUpdate: vi.fn(),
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

    it('asks again before removing the last authorized user', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'showNotification').mockImplementation(() => {})
        const submit = vi.spyOn(api, 'apisixWhitelistCreate').mockResolvedValue({ success: true })
        const wrapper = mount(WhitelistEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await wrapper.vm.show({ id: 'sample', name: 'Sample', status: 1, priority: 0, enable_websocket: false, consumers: ['alice'] })
            await wrapper.get('button.btn-tag-remove').trigger('click')
            const save = wrapper.get('button.btn-amber[aria-busy]')
            await save.trigger('click')
            expect(portal.confirm.show).toBe(true)
            expect(portal.confirm.title).toBe('删除授权')
            expect(portal.confirm.message).toContain('若未配置其他认证，路由可能变为公开')
            expect(submit).not.toHaveBeenCalled()
            portal.closeConfirm()
            expect(submit).not.toHaveBeenCalled()
            await save.trigger('click')
            await portal.handleConfirm()
            expect(submit).toHaveBeenCalledExactlyOnceWith({ route_id: 'sample', consumers: [], key_auth: undefined })
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it.each([false, true])('does not submit a stale whitelist confirmation after unmount (replaced: %s)', async replaced => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'showNotification').mockImplementation(() => {})
        const submit = vi.spyOn(api, 'apisixWhitelistCreate').mockResolvedValue({ success: true })
        const wrapper = mount(WhitelistEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        const otherConfirm = vi.fn()
        let staleConfirm: typeof portal.confirm.onConfirm
        try {
            try {
                await wrapper.vm.show({ id: 'sample', name: 'Sample', status: 1, priority: 0, enable_websocket: false, consumers: ['alice'] })
                await wrapper.get('button.btn-tag-remove').trigger('click')
                await wrapper.get('button.btn-amber[aria-busy]').trigger('click')
                staleConfirm = portal.confirm.onConfirm
                expect(staleConfirm).toBeTypeOf('function')
                if (replaced) {
                    portal.showConfirm({ onConfirm: otherConfirm })
                }
            } finally {
                wrapper.unmount()
            }
            await staleConfirm?.()
            expect(submit).not.toHaveBeenCalled()
            expect(portal.confirm.show).toBe(replaced)
            expect(portal.confirm.onConfirm).toBe(replaced ? otherConfirm : null)
        } finally {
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

    it('distinguishes a failed plugin import lookup from a route with no plugins', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const route: ApisixRoute = { id: 'empty', name: 'Empty', status: 1, priority: 0, enable_websocket: false }
        const other = { ...route, id: 'failed' }
        vi.spyOn(api, 'apisixRouteInspect')
            .mockRejectedValueOnce(new Error('lookup failed'))
            .mockResolvedValueOnce({ success: true, payload: route })
        const wrapper = mount(PluginConfigPanel, {
            props: { showImport: true, routes: [other, route] },
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { CodeEditor: true }, config: { errorHandler: vi.fn() } },
        })
        try {
            await wrapper.get('button.btn-panel-toggle').trigger('click')
            const source = wrapper.get('select[aria-label="选择来源路由..."]')
            await source.setValue(other.id)
            await flushPromises()
            expect(wrapper.text()).toContain('加载失败')
            expect(wrapper.text()).not.toContain('该路由没有插件配置')

            await source.setValue(route.id)
            await flushPromises()
            expect(wrapper.text()).toContain('该路由没有插件配置')
            expect(wrapper.text()).not.toContain('加载失败')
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
            global: {
                plugins: [pinia], mocks: { $t: (key: string) => key },
                stubs: { Teleport: true, CodeEditor: { name: 'CodeEditor', props: ['modelValue'], template: '<div />' } },
            },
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
            const editor = wrapper.getComponent({ name: 'CodeEditor' })
            expect(editor.element.closest('[style*="display: none"]')).not.toBeNull()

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

    it('compares both APISIX editors with the local APISIX container and matches remote overlays by ID', async () => {
        clearUpstreamTargetCache()
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(perm => !perm.includes('/apisix/'))
        portal.nodes = [
            { id: 'peer', name: '节点 B', status: 'active', hostname: 'host-b', os: 'linux', arch: 'amd64', createdAt: '', online: true, latency: 5, negotiated: true },
        ]
        const app = { state: 'running', status: 'Up', ports: ['8080:3000/tcp'], created: 1, image: 'app:1' }
        const overlay = { driver: 'overlay', scope: 'swarm', subnet: '' }
        vi.mocked(api.dockerContainerList).mockResolvedValue({
            success: true,
            payload: [
                { ...app, id: 'a', name: 'edge', image: 'apache/apisix:3', networks: ['local-a', 'private'] },
                { ...app, id: 'c', name: 'caddy', image: 'caddy:2', networks: ['local-b'] },
            ],
        })
        vi.mocked(api.dockerNetworkList).mockResolvedValue({
            success: true,
            payload: [{ ...overlay, id: 'id-a', name: 'local-a' }, { ...overlay, id: 'id-b', name: 'local-b' }],
        })
        vi.mocked(api.nodeNetworkList).mockResolvedValue({
            success: true,
            payload: [{ ...overlay, id: 'id-a', name: 'peer-a' }, { ...overlay, id: 'id-b', name: 'peer-b' }],
        })
        vi.mocked(api.nodeContainerList).mockResolvedValue({
            success: true,
            payload: [
                { ...app, id: 'x', name: 'api', networks: ['peer-a', 'private'] },
                { ...app, id: 'y', name: 'web', networks: ['peer-b', 'private'] },
            ],
        })
        vi.mocked(api.swarmServiceList).mockResolvedValue({ success: true, payload: [] })
        const global = { plugins: [pinia], mocks: { $t: (key: string, ...args: unknown[]) => translate(key, 'zh-Hans', ...args) }, stubs: { Teleport: true, CodeEditor: true } }
        for (const editor of [RouteEditModal, UpstreamEditModal]) {
            const wrapper = mount(editor, { global })
            try {
                await wrapper.vm.show(null, [])
                await flushPromises()
                await wrapper.get('input[role="combobox"]').trigger('focus')
                await wrapper.get('button[title="节点 B"]').trigger('click')
                await wrapper.get('select[aria-label="网络"]').setValue('private')
                const [apiTarget, webTarget] = wrapper.findAll('[role="option"]')
                expect(apiTarget.text()).not.toContain('共同网络')
                expect(webTarget.text()).not.toContain('共同网络')
                await apiTarget.trigger('click')
                expect(wrapper.get('[role="status"]').text()).toContain('共同网络 local-a')
                await wrapper.get('input[role="combobox"]').trigger('focus')
                await wrapper.get('[title="web"]').trigger('click')
                expect(wrapper.get('[role="status"]').text()).toContain('未发现共同网络')
                expect(wrapper.get('[role="status"]').text()).toContain('按容器名访问可能失败')
                expect(wrapper.get<HTMLInputElement>('input[role="combobox"]').element.value).toBe('web')
            } finally {
                wrapper.unmount()
            }
        }
    })

    it('preselects a gateway with a published web port without changing the saved APISIX upstream', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockImplementation(key => key === 'GET /api/docker/containers')
        const base = { state: 'running', status: 'Up', ports: ['80/tcp'], created: 1 }
        vi.mocked(api.dockerContainerList).mockResolvedValue({
            success: true,
            payload: [
                { ...base, id: 'gw2', name: 'edge-b', image: 'apache/apisix:3', ports: ['9080/tcp'], networks: ['red'] },
                { ...base, id: 'gw1', name: 'edge-a', image: 'rehiy/isrvd:apisix', ports: ['80:9080/tcp'], networks: ['blue'] },
                { ...base, id: 'web1', name: 'first', image: 'app', networks: ['blue'] },
                { ...base, id: 'web2', name: 'second', image: 'app', networks: ['red'] },
            ],
        })
        const nodes = [{ host: 'first', port: 80, weight: 1 }, { host: 'second', port: 80, weight: 2 }]
        const original = { name: 'apps', desc: '', type: 'roundrobin', scheme: 'grpcs', pass_host: 'pass', nodes } as const
        const update = vi.mocked(api.apisixUpstreamUpdate).mockResolvedValue({ success: true })
        const wrapper = mount(UpstreamEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string, ...args: unknown[]) => translate(key, 'zh-Hans', ...args) }, stubs: { Teleport: true } },
        })
        try {
            await wrapper.vm.show({ id: '1', ...original })
            await flushPromises()
            expect(wrapper.text()).toContain('gRPC (TLS)')
            const messages = () => wrapper.findAll('[role="status"]').map(el => el.text())
            expect(messages()).toEqual([expect.stringContaining('共同网络 blue'), expect.stringContaining('未发现共同网络')])
            expect(messages()[0]).toContain('edge-a（推测）')
            await wrapper.findAll('input[role="combobox"]')[1].trigger('focus')
            const reference = wrapper.get<HTMLSelectElement>('select[aria-label="对照网关"]')
            expect(reference.element.value).toBe('local:gw1')
            await reference.setValue('none')
            expect(messages()).toEqual([expect.stringContaining('未确认网关网络'), expect.stringContaining('未确认网关网络')])
            await reference.setValue('local:gw2')
            expect(messages()).toEqual([expect.stringContaining('未发现共同网络'), expect.stringContaining('共同网络 red')])
            await wrapper.get('button.btn-emerald[aria-busy]').trigger('click')
            await flushPromises()
            expect(update).toHaveBeenCalledExactlyOnceWith('1', original)
            await wrapper.vm.show({ id: '1', ...original })
            await flushPromises()
            expect(messages()[0]).toContain('edge-a（推测）')
        } finally {
            wrapper.unmount()
        }
    })

    it('blocks an incomplete replacement row and preserves the other APISIX upstream and weights', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockImplementation(key => key === 'GET /api/docker/containers')
        vi.mocked(api.dockerContainerList).mockResolvedValue({
            success: true,
            payload: [{ id: 'job', name: 'no-ports', image: 'app', state: 'running', status: 'Up', ports: [], created: 1 }],
        })
        const update = vi.mocked(api.apisixUpstreamUpdate).mockClear().mockResolvedValue({ success: true })
        const wrapper = mount(UpstreamEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string, ...args: unknown[]) => translate(key, 'zh-Hans', ...args) }, stubs: { Teleport: true } },
        })
        try {
            const first = { host: 'old', port: 7070, weight: 1 }
            await wrapper.vm.show({
                id: 'up-1', name: 'pool', type: 'roundrobin',
                nodes: [first, { host: 'second', port: 5050, weight: 9 }],
            })
            await flushPromises()
            await wrapper.findAll('input[role="combobox"]')[1].trigger('focus')
            await wrapper.get('[role="option"]').trigger('click')
            const rows = wrapper.findAll<HTMLInputElement>('input[role="combobox"]')
            expect(rows.map(row => row.element.value)).toEqual(['old', 'no-ports'])
            const ports = wrapper.findAll<HTMLInputElement>('input[placeholder="请输入端口"]')
            expect(ports[1].element.value).toBe('')
            const submit = () => wrapper.get<HTMLButtonElement>('button.btn-emerald[aria-busy]')
            expect(submit().element.disabled).toBe(true)
            await submit().trigger('click')
            await flushPromises()
            expect(update).not.toHaveBeenCalled()
            expect(wrapper.emitted('success')).toBeUndefined()
            expect(wrapper.get('[role="alert"]').text()).toContain('第 2 行的端口')
            await ports[1].setValue('6060')
            expect(wrapper.find('[role="alert"]').exists()).toBe(false)
            expect(submit().element.disabled).toBe(false)
            await submit().trigger('click')
            await flushPromises()
            expect(update).toHaveBeenCalledExactlyOnceWith('up-1', expect.objectContaining({
                nodes: [first, { host: 'no-ports', port: 6060, weight: 9 }],
            }))
        } finally {
            wrapper.unmount()
            update.mockClear()
            vi.restoreAllMocks()
        }
    })

    it('requires explicit removal of a cleared existing APISIX node and skips a blank new row', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockImplementation(key => key === 'GET /api/docker/containers')
        vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: [] })
        const update = vi.mocked(api.apisixUpstreamUpdate).mockClear().mockResolvedValue({ success: true })
        const wrapper = mount(UpstreamEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string, ...args: unknown[]) => translate(key, 'zh-Hans', ...args) }, stubs: { Teleport: true } },
        })
        try {
            const first = { host: 'first', port: 80, weight: 0 }
            await wrapper.vm.show({
                id: 'pool', name: 'pool', type: 'roundrobin',
                nodes: [first, { host: 'second', port: 90, weight: 1 }],
            })
            await flushPromises()
            await wrapper.get('button.btn-secondary.btn-sm').trigger('click')
            await wrapper.findAll('input[role="combobox"]')[1].setValue('')
            const submit = () => wrapper.get('button.btn-emerald[aria-busy]')
            await submit().trigger('click')
            await flushPromises()
            expect(update).not.toHaveBeenCalled()
            expect(wrapper.get('[role="alert"]').text()).toContain('第 2 行')
            await wrapper.findAll('button[title="删除节点"]')[1].trigger('click')
            expect(wrapper.findAll('input[role="combobox"]')).toHaveLength(2)
            expect(wrapper.find('[role="alert"]').exists()).toBe(false)
            await submit().trigger('click')
            await flushPromises()
            expect(update).toHaveBeenCalledExactlyOnceWith('pool', expect.objectContaining({ nodes: [first] }))
        } finally {
            wrapper.unmount()
            update.mockClear()
            vi.restoreAllMocks()
        }
    })

    it('validates every manually entered APISIX row before creating an upstream', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(false)
        const create = vi.mocked(api.apisixUpstreamCreate).mockResolvedValue({ success: true })
        const wrapper = mount(UpstreamEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string, ...args: unknown[]) => translate(key, 'zh-Hans', ...args) }, stubs: { Teleport: true } },
        })
        try {
            await wrapper.vm.show(null)
            await wrapper.get('input[placeholder="请输入上游名称"]').setValue('pool')
            await wrapper.get('button.btn-secondary.btn-sm').trigger('click')
            const hosts = wrapper.findAll('input[placeholder="请输入 Host（IP 或域名）"]')
            const ports = wrapper.findAll('input[placeholder="请输入端口"]')
            const submit = () => wrapper.get('button.btn-emerald[aria-busy]')
            await hosts[0].setValue('first')
            await ports[0].setValue('1')
            await ports[1].setValue('65535')
            await submit().trigger('click')
            expect(wrapper.get('[role="alert"]').text()).toContain('第 2 行的上游主机')
            expect(create).not.toHaveBeenCalled()
            await hosts[1].setValue(' second ')
            for (const port of ['', '0', '1.5', '1e3', '65536']) {
                await ports[1].setValue(port)
                await submit().trigger('click')
                expect(create).not.toHaveBeenCalled()
                expect(wrapper.get('[role="alert"]').text()).toContain('第 2 行的端口')
            }
            await ports[1].setValue('65535')
            await submit().trigger('click')
            await flushPromises()
            expect(create).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
                nodes: [{ host: 'first', port: 1, weight: 1 }, { host: 'second', port: 65535, weight: 1 }],
            }))
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('reopens a second loopback forward and lets each APISIX row keep or type its own port', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(key => key === 'GET /api/node/nodes')
        portal.nodes = [{
            id: 'node-b-12345', name: '节点 B', status: 'active', hostname: 'host-b', os: 'linux', arch: 'amd64',
            createdAt: '', online: true, latency: 5, negotiated: true,
            portmaps: [
                { proto: 'tcp', bind: '127.0.0.1', listen: 18080, target: 'web:80' },
                { proto: 'tcp', bind: '127.0.0.1', listen: 18081, target: 'api:8080' },
            ],
        }]
        const update = vi.mocked(api.apisixUpstreamUpdate).mockClear().mockResolvedValue({ success: true })
        const wrapper = mount(UpstreamEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            const first = { host: '127.0.0.1', port: 18081, weight: 5 }
            await wrapper.vm.show({
                id: 'pool', name: 'pool', type: 'roundrobin',
                nodes: [first, { host: '127.0.0.1', port: 18080, weight: 2 }],
            })
            await flushPromises()
            const ports = () => wrapper.findAll<HTMLInputElement>('input[placeholder="请输入端口"]')
            expect(ports().map(p => p.element.value)).toEqual(['18081', '18080'])
            const hosts = () => wrapper.findAll('input[role="combobox"]')
            await hosts()[0].trigger('focus')
            const selected = () => wrapper.findAll('[role="option"][aria-selected="true"]')
            expect(selected()).toHaveLength(1)
            expect(selected()[0].text()).toContain('18081')
            await hosts()[0].trigger('keydown', { key: 'Enter' })
            await ports()[1].setValue('18888')
            await hosts()[1].trigger('focus')
            expect(selected()).toHaveLength(0)
            await hosts()[1].trigger('keydown', { key: 'Enter' })
            await wrapper.get('button.btn-emerald[aria-busy]').trigger('click')
            await flushPromises()
            expect(update).toHaveBeenCalledExactlyOnceWith('pool', expect.objectContaining({
                nodes: [first, { host: '127.0.0.1', port: 18888, weight: 2 }],
            }))
        } finally {
            wrapper.unmount()
            update.mockClear()
            vi.restoreAllMocks()
        }
    })

    it.each([
        { invalid: '0', valid: 1 },
        { invalid: '65536', valid: 65535 },
        { invalid: '1.5', valid: 18888 },
    ])('keeps the inline APISIX port when typing a forwarding address and rejects $invalid until corrected to $valid', async ({ invalid, valid }) => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(key => ['GET /api/node/nodes', 'GET /api/apisix/route/:id'].includes(key))
        portal.nodes = [{
            id: 'node-b-12345', name: '节点 B', status: 'active', hostname: 'host-b', os: 'linux', arch: 'amd64',
            createdAt: '', online: true, latency: 5, negotiated: true,
            portmaps: [{ proto: 'tcp', bind: '127.0.0.1', listen: 20022, target: '127.0.0.1:22' }],
        }]
        const route: ApisixRoute = {
            id: 'r1', name: 'proxy', uri: '/web', status: 1, priority: 0, enable_websocket: false,
            upstream: { type: 'roundrobin', nodes: { 'old:8888': 1 } },
        }
        vi.mocked(api.apisixRouteInspect).mockResolvedValue({ success: true, payload: route })
        const update = vi.mocked(api.apisixRouteUpdate).mockClear().mockResolvedValue({ success: true })
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            await wrapper.vm.show(route, [])
            await flushPromises()
            await wrapper.get('input[role="combobox"]').setValue('127.0.0.1')
            const port = () => wrapper.get<HTMLInputElement>('input[placeholder="请输入端口"]')
            const submit = () => wrapper.get('button.btn-indigo[aria-busy]').trigger('click')
            expect(port().element.value).toBe('8888')
            await port().setValue(invalid)
            await submit()
            await flushPromises()
            expect(update).not.toHaveBeenCalled()
            expect(wrapper.emitted('success')).toBeUndefined()
            await port().setValue(String(valid))
            await submit()
            await flushPromises()
            expect(update).toHaveBeenCalledExactlyOnceWith('r1', expect.objectContaining({
                upstream: expect.objectContaining({ nodes: [{ host: '127.0.0.1', port: valid, weight: 1 }] }),
            }))
        } finally {
            wrapper.unmount()
            update.mockClear()
            vi.restoreAllMocks()
        }
    })

    it.each([
        { filteredRow: 0, expectedTab: '全部', expectedNetwork: '', expectedPort: 8081 },
        { filteredRow: 1, expectedTab: 'Peer', expectedNetwork: 'ovnet', expectedPort: 8080 },
    ])('keeps the surviving row’s filters and port after selecting a peer in row $filteredRow and removing row 0', async ({ filteredRow, expectedTab, expectedNetwork, expectedPort }) => {
        clearUpstreamTargetCache()
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(key => key !== 'GET /api/swarm/services')
        portal.nodes = [
            { id: 'testworker01', name: 'Peer', status: 'active', hostname: 'peer', os: 'linux', arch: 'amd64', createdAt: '', online: true, latency: 1, negotiated: true },
        ]
        const network = { id: 'shared', name: 'ovnet', driver: 'overlay', scope: 'swarm', subnet: '' }
        const app = { name: 'api-b', image: 'app', state: 'running', status: 'Up', networks: ['ovnet'], created: 1 }
        vi.mocked(api.dockerNetworkList).mockResolvedValueOnce({ success: true, payload: [network] })
        vi.mocked(api.nodeNetworkList).mockResolvedValueOnce({ success: true, payload: [network] })
        vi.mocked(api.dockerContainerList).mockResolvedValueOnce({ success: true, payload: [{ ...app, id: 'local', ports: ['8081/tcp'] }] })
        vi.mocked(api.nodeContainerList).mockResolvedValueOnce({ success: true, payload: [{ ...app, id: 'remote', ports: ['8080/tcp'] }] })
        const remaining = { host: 'api-b', port: 8081, weight: 5 }
        const update = vi.mocked(api.apisixUpstreamUpdate).mockClear().mockResolvedValueOnce({ success: true })
        // 使用真实 Teleport，避免校验更新时测试桩重建选择器、丢失行内状态。
        const modal = mount(UpstreamEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key } },
        })
        try {
            await modal.vm.show({ id: 'pool', name: 'Pool', type: 'roundrobin', nodes: [{ host: 'api-a', port: 8080, weight: 1 }, remaining] })
            await flushPromises()
            const wrapper = new DOMWrapper(document.body).get('[role="dialog"]')
            const input = wrapper.findAll('input[role="combobox"]')[filteredRow]
            await input.trigger('focus')
            await wrapper.get('button[title="Peer"]').trigger('click')
            await wrapper.get('select[aria-label="网络"]').setValue('ovnet')
            await wrapper.get('button.select-item-primary').trigger('click')
            await wrapper.findAll('button[title="删除节点"]')[0].trigger('click')
            const host = wrapper.get<HTMLInputElement>('input[role="combobox"]')
            expect(host.element.value).toBe('api-b')
            expect(wrapper.get<HTMLSelectElement>('.panel-frame select.input').element.value).toBe(String(expectedPort))
            await host.trigger('focus')
            expect(wrapper.get('button[aria-pressed="true"][title]').attributes('title')).toBe(expectedTab)
            expect(wrapper.get<HTMLSelectElement>('select[aria-label="网络"]').element.value).toBe(expectedNetwork)
            await host.trigger('keydown', { key: 'Escape' })
            await wrapper.get('button.btn-emerald[aria-busy]').trigger('click')
            await flushPromises()
            expect(update).toHaveBeenCalledExactlyOnceWith('pool', expect.objectContaining({ nodes: [{ ...remaining, port: expectedPort }] }))
        } finally {
            modal.unmount()
            update.mockClear()
            clearUpstreamTargetCache()
        }
    })

    it('keeps the selected node’s port on Enter for a same-name host in both APISIX editors', async () => {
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
            const routeHost = () => routeWrapper.get<HTMLInputElement>('input[role="combobox"]')
            await routeHost().trigger('focus')
            await routeWrapper.get('button[title="节点 B"]').trigger('click')
            await routeWrapper.get('button.select-item-primary').trigger('click')
            expect(routeHost().element.value).toBe('compose-api')
            expect(routeWrapper.get<HTMLSelectElement>('select.input').element.value).toBe('3000')
            await routeHost().trigger('focus')
            await routeHost().trigger('keydown', { key: 'Enter' })
            expect(routeWrapper.get<HTMLSelectElement>('select.input').element.value).toBe('3000')
            await routeHost().trigger('focus')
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
            const upstreamHost = () => upstreamWrapper.get<HTMLInputElement>('input[role="combobox"]')
            await upstreamHost().trigger('focus')
            await upstreamWrapper.get('button[title="节点 B"]').trigger('click')
            await upstreamWrapper.get('button.select-item-primary').trigger('click')
            expect(upstreamHost().element.value).toBe('compose-api')
            const portSelect = () => upstreamWrapper.findAll<HTMLSelectElement>('select.input').find(s => s.element.value === '3000')
            expect(portSelect()).toBeDefined()
            await upstreamHost().trigger('focus')
            await upstreamHost().trigger('keydown', { key: 'Enter' })
            expect(portSelect()).toBeDefined()
            await upstreamHost().setValue('')
            expect(upstreamWrapper.get<HTMLInputElement>('input[placeholder="请输入端口"]').element.value).toBe('')
        } finally {
            upstreamWrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
