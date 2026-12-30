import { flushPromises, mount } from '@vue/test-utils'
import { AxiosError } from 'axios'
import { createPinia } from 'pinia'
import { assert, describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { clearUpstreamTargetCache } from '@/helper/upstream-targets'

import { translate } from '@/locales'

import BasicAuthEditModal from '@/views/caddy/widget/basic-auth-edit-modal.vue'
import CertDetailModal from '@/views/caddy/widget/cert-detail-modal.vue'
import RouteEditModal from '@/views/caddy/widget/route-edit-modal.vue'
import ServerEditModal from '@/views/caddy/widget/server-edit-modal.vue'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({
    default: {
        caddyBasicAuthUserCreate: vi.fn(),
        caddyBasicAuthConfigUpdate: vi.fn(),
        caddyBasicAuthSnapshot: vi.fn(),
        caddyRouteCreate: vi.fn(),
        caddyRouteSnapshot: vi.fn(),
        caddyRouteUpdate: vi.fn(),
        dockerContainerList: vi.fn(),
        dockerNetworkList: vi.fn(),
        swarmServiceList: vi.fn(),
        nodeContainerList: vi.fn(),
        nodeNetworkList: vi.fn(),
    },
}))

describe('views/caddy/widget', () => {
    it('exports Caddy edit widgets', () => {
        expectVueComponents([BasicAuthEditModal, CertDetailModal, RouteEditModal, ServerEditModal])
    })

    it('keeps the protocol picker in tag mode with shared selection rows', async () => {
        const wrapper = mount(ServerEditModal, {
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            wrapper.vm.show(null)
            await flushPromises()
            const search = wrapper.get('[role="combobox"]')
            await search.trigger('focus')
            const first = wrapper.get<HTMLLabelElement>('.select-item[role="option"]')
            expect(first.text()).toBe('H1')
            first.element.click()
            await flushPromises()
            expect(wrapper.get('.select-item[role="option"]').attributes('aria-selected')).toBe('true')
            expect(wrapper.get('.btn-tag-remove').element.parentElement?.textContent?.trim()).toBe('H1')
            await wrapper.get('.btn-tag-remove').trigger('click')
            expect(wrapper.get('.select-item[role="option"]').attributes('aria-selected')).toBe('false')
        } finally {
            wrapper.unmount()
        }
    })

    it.each(['setup', 'addUser'] as const)('submits the correct user creation payload in %s mode', async mode => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockReturnValue(true)
        const notify = vi.spyOn(portal, 'showNotification').mockImplementation(() => undefined)
        const createUser = vi.spyOn(api, 'caddyBasicAuthUserCreate').mockResolvedValue({ success: true })
        vi.spyOn(api, 'caddyBasicAuthSnapshot').mockResolvedValue({ success: true, payload: { revision: 'r1', routes: [] } })
        vi.spyOn(api, 'caddyRouteSnapshot').mockResolvedValue({ success: true, payload: { revision: 'r1', routes: [{ index: 0 }] } })
        const wrapper = mount(BasicAuthEditModal, {
            props: { server: 'srv1' },
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            if (mode === 'setup') {
                await wrapper.vm.showSetup()
                await flushPromises()
                await wrapper.get('select').setValue('0')
            } else {
                wrapper.vm.showAddUser({ index: 0, revision: 'r1', name: 'route', realm: '', forwardHeader: 'X-Remote-User', users: [], handlers: [] })
                await flushPromises()
            }
            await wrapper.get('input[placeholder="请输入用户名"]').setValue(' alice ')
            await wrapper.get('input[type="password"]').setValue('password')
            await wrapper.get('button[aria-busy]').trigger('click')
            await flushPromises()
            expect(createUser).toHaveBeenCalledExactlyOnceWith(0, {
                username: 'alice', password: 'password', revision: 'r1', realm: undefined, forwardHeader: 'X-Remote-User',
            }, 'srv1')
            expect(notify).toHaveBeenCalledWith('success', mode === 'setup' ? '认证配置成功' : '账号 "{0}" 添加成功')
            expect(wrapper.emitted('success')).toHaveLength(1)
        } finally {
            wrapper.unmount()
        }
    })

    it.each([
        ['addUser', 404, 'target_not_found'], ['edit', 409, 'revision_conflict'],
    ] as const)('retains the %s draft on retryable errors and invalidates it on a marked %i', async (mode, status, code) => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const submit = vi.mocked(mode === 'edit' ? api.caddyBasicAuthConfigUpdate : api.caddyBasicAuthUserCreate)
        const retryable = [
            Object.assign(new AxiosError(), { response: { status: mode === 'edit' ? 503 : 400 } }),
            Object.assign(new AxiosError(), { response: { status, data: { success: false, message: 'upstream rejection' } } }),
        ]
        const stale = Object.assign(new AxiosError(), { response: { status, data: { success: false, payload: { code } } } })
        submit.mockReset()
        for (const error of retryable) {
            submit.mockRejectedValueOnce(error)
        }
        submit.mockRejectedValueOnce(stale)
        const errorHandler = vi.fn()
        const wrapper = mount(BasicAuthEditModal, {
            props: { server: 'srv1' },
            global: { plugins: [pinia], config: { errorHandler }, mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        const route = { index: 0, revision: 'r1', name: 'route', realm: '', forwardHeader: '', users: [{ username: 'one' }], handlers: [] }
        try {
            const field = mode === 'edit' ? 'input[placeholder^="留空"]' : 'input[type="password"]'
            if (mode === 'edit') {
                wrapper.vm.showEdit(route)
            } else {
                wrapper.vm.showAddUser(route)
                await flushPromises()
                await wrapper.get('input[placeholder="请输入用户名"]').setValue('alice')
            }
            await flushPromises()
            await wrapper.get(field).setValue('draft value')
            const button = () => wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]')
            for (let attempt = 0; attempt < retryable.length; attempt++) {
                await button().trigger('click')
                await flushPromises()
                expect(wrapper.emitted('refresh')).toBeUndefined()
                expect(wrapper.get<HTMLInputElement>(field).element.value).toBe('draft value')
                expect(button().element.disabled).toBe(false)
            }

            await button().trigger('click')
            await flushPromises()
            const [firstCall] = submit.mock.calls
            expect(submit.mock.calls).toEqual(retryable.concat(stale).map(() => firstCall))
            expect(errorHandler.mock.calls.map(call => call[0])).toEqual([...retryable, stale])
            expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
            expect(wrapper.emitted('refresh')).toHaveLength(1)
            expect(wrapper.emitted('success')).toBeUndefined()
        } finally {
            wrapper.unmount()
        }
    })

    it('automatically loads route positions and only offers retry after a failed load', async () => {
        const snapshot = vi.mocked(api.caddyRouteSnapshot).mockReset()
            .mockResolvedValueOnce({ success: false })
            .mockResolvedValue({ success: true, payload: { revision: 'r1', routes: [] } })
        const wrapper = mount(RouteEditModal, {
            props: { servers: [{ id: 'srv0', name: 'srv0' }, { id: 'srv1', name: 'srv1' }] },
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            wrapper.vm.show(null, 'srv0')
            await flushPromises()
            const position = () => wrapper.findAll<HTMLSelectElement>('select')[1]
            const submit = () => wrapper.get<HTMLButtonElement>('.modal-footer-actions .btn-indigo')
            const retry = () => wrapper.find('button.btn-secondary.btn-sm')
            expect(snapshot).toHaveBeenCalledExactlyOnceWith('srv0')
            expect(position().element.disabled).toBe(true)
            expect(submit().element.disabled).toBe(true)
            expect(retry().text()).toBe('重试')
            await retry().trigger('click')
            await flushPromises()
            expect(snapshot.mock.calls).toEqual([['srv0'], ['srv0']])
            expect(position().element.disabled).toBe(false)
            expect(submit().element.disabled).toBe(false)
            expect(position().element.closest('label')?.parentElement?.querySelector('button')).toBeNull()
            await wrapper.get('select').setValue('srv1')
            await flushPromises()
            expect(snapshot.mock.calls).toEqual([['srv0'], ['srv0'], ['srv1']])
        } finally {
            wrapper.unmount()
        }
    })

    it('reloads conflicting route positions without clearing the form or resubmitting', async () => {
        const snapshot = vi.mocked(api.caddyRouteSnapshot).mockReset()
            .mockResolvedValueOnce({ success: true, payload: { revision: 'r1', routes: [{ index: 0 }] } })
            .mockResolvedValueOnce({ success: true, payload: { revision: 'r2', routes: [{ index: 0 }, { index: 1 }] } })
        const create = vi.mocked(api.caddyRouteCreate).mockReset()
            .mockRejectedValueOnce(Object.assign(new AxiosError(), { response: { status: 409 } }))
            .mockResolvedValueOnce({ success: true })
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            wrapper.vm.show(null, 'srv0')
            await flushPromises()
            const position = () => wrapper.findAll<HTMLSelectElement>('select')[1]
            const upstream = () => wrapper.get<HTMLTextAreaElement>('textarea[placeholder="请输入上游地址"]')
            const submit = () => wrapper.get('.modal-footer-actions .btn-indigo')
            await position().setValue('0')
            await upstream().setValue('backend:8080')
            await submit().trigger('click')
            await flushPromises()
            expect(create).toHaveBeenCalledExactlyOnceWith(expect.any(Object), 'srv0', { index: 0, revision: 'r1' })
            expect(snapshot.mock.calls).toEqual([['srv0'], ['srv0']])
            expect(position().element.value).toBe('recommended')
            expect(Array.from(position().element.options, option => option.value)).toContain('1')
            expect(upstream().element.value).toBe('backend:8080')
            expect(wrapper.emitted('success')).toBeUndefined()
            await position().setValue('1')
            await submit().trigger('click')
            await flushPromises()
            expect(create).toHaveBeenNthCalledWith(2, expect.any(Object), 'srv0', { index: 1, revision: 'r2' })
            expect(wrapper.emitted('success')).toHaveLength(1)
        } finally {
            wrapper.unmount()
        }
    })

    it('clears stale ports and edits just the first upstream when switching or clearing a Caddy target', async () => {
        clearUpstreamTargetCache()
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(key => key === 'GET /api/docker/containers')
        vi.spyOn(api, 'caddyRouteSnapshot').mockResolvedValue({ success: true, payload: { revision: 'r1', routes: [] } })
        vi.spyOn(api, 'dockerContainerList').mockResolvedValue({
            success: true,
            payload: [
                { id: 'c1', name: 'server', image: 'app:1', state: 'running', status: 'Up', ports: ['8080/tcp'], created: 1 },
                { id: 'c2', name: 'scheduler', image: 'app:1', state: 'running', status: 'Up', ports: [], created: 1 },
            ],
        })
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            wrapper.vm.show(null)
            await flushPromises()
            const host = wrapper.get('input[role="combobox"]')
            const upstreams = wrapper.get<HTMLTextAreaElement>('textarea[placeholder="请输入上游地址"]')
            await upstreams.setValue('server:8080\nbackup:9000')
            await host.trigger('focus')
            await wrapper.findAll('[role="option"]')[1].trigger('click')
            expect(wrapper.get<HTMLInputElement>('input[placeholder="请输入端口"]').element.value).toBe('')
            expect(upstreams.element.value).toBe('scheduler\nbackup:9000')
            await host.setValue('')
            expect(upstreams.element.value.trim()).toBe('backup:9000')
            await host.setValue('server')
            expect(upstreams.element.value).toBe('server:8080\nbackup:9000')
            await upstreams.setValue('server:8080')
            await host.setValue('')
            expect(upstreams.element.value).toBe('')
            expect(wrapper.get<HTMLInputElement>('input[placeholder="请输入端口"]').element.value).toBe('')
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('warns about separate Caddy networks without preventing selection or editing the upstream', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(key => key === 'GET /api/docker/containers')
        vi.mocked(api.caddyRouteSnapshot).mockResolvedValue({ success: true, payload: { revision: 'r1', routes: [] } })
        const base = { state: 'running', status: 'Up', ports: ['80/tcp'], created: 1 }
        vi.mocked(api.dockerContainerList).mockResolvedValue({
            success: true,
            payload: [
                { ...base, id: 'gw', name: 'edge', image: 'registry.local:5000/team/isrvd:caddy', networks: ['admin', 'ovnet'] },
                { ...base, id: 'app', name: 'web', image: 'app:1', networks: ['private'] },
                { ...base, id: 'api', name: 'backend', image: 'app:1', networks: ['private', 'ovnet'] },
            ],
        })
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string, ...args: unknown[]) => translate(key, 'zh-Hans', ...args) }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            wrapper.vm.show(null)
            await flushPromises()
            const host = wrapper.get('input[role="combobox"]')
            await host.trigger('focus')
            expect(wrapper.get<HTMLSelectElement>('select[aria-label="对照网关"]').element.value).toBe('local:gw')
            await wrapper.get('select[aria-label="网络"]').setValue('private')
            const [web, backend] = wrapper.findAll('[role="option"]')
            expect(web.text()).not.toContain('未发现共同网络')
            expect(backend.text()).not.toContain('共同网络')
            expect(wrapper.text()).toContain('未测试连通性')
            await web.trigger('click')
            expect(wrapper.get<HTMLTextAreaElement>('textarea[placeholder="请输入上游地址"]').element.value).toBe('web:80')
            expect(wrapper.get('[role="status"]').text()).toContain('edge（推测）')
            expect(wrapper.get('[role="status"]').text()).toContain('按容器名访问可能失败')
            await host.trigger('focus')
            await wrapper.get('[title="backend"]').trigger('click')
            expect(wrapper.get('[role="status"]').text()).toContain('共同网络 ovnet')
            expect(wrapper.text()).not.toContain('按容器名访问可能失败')
            await host.setValue('manual.example.com')
            expect(wrapper.find('[role="status"]').exists()).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })

    it('distinguishes missing network permissions from a confirmed lack of a shared overlay', async () => {
        clearUpstreamTargetCache()
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(key => ['GET /api/docker/containers', 'GET /api/node/nodes'].includes(key))
        portal.nodes = [
            { id: 'peer', name: '节点 B', status: 'active', hostname: 'host-b', os: 'linux', arch: 'amd64', createdAt: '', online: true, latency: 5, negotiated: true },
        ]
        vi.mocked(api.caddyRouteSnapshot).mockResolvedValue({ success: true, payload: { revision: 'r1', routes: [] } })
        vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: [] })
        vi.mocked(api.nodeContainerList).mockResolvedValue({
            success: true,
            payload: [{ id: 'r1', name: 'service', image: 'app:1', state: 'running', status: 'Up', ports: ['80/tcp'], networks: ['shared'], created: 1 }],
        })
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            wrapper.vm.show(null)
            await flushPromises()
            await wrapper.get('input[role="combobox"]').setValue('service')
            const item = wrapper.get('button.select-item:disabled')
            expect(wrapper.text()).toContain('暂不可选的远程容器')
            expect(wrapper.text()).not.toContain('不可直连')
            expect(item.text()).toContain('网络信息不足')
            expect(item.text()).not.toContain('未与当前节点共享')
        } finally {
            wrapper.unmount()
        }
    })

    it('keeps a manual Caddy port until a specific forward is picked and validates subsequent port edits', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(key => key === 'GET /api/node/nodes')
        portal.nodes = [{
            id: 'node-b-12345', name: '节点 B', status: 'active', hostname: 'host-b', os: 'linux', arch: 'amd64',
            createdAt: '', online: true, latency: 5, negotiated: true,
            portmaps: [
                { proto: 'tcp', bind: '127.0.0.1', listen: 18081, target: 'api:8080' },
                { proto: 'tcp', bind: '127.0.0.1', listen: 18080, target: 'web:80' },
                { proto: 'udp', bind: '127.0.0.1', listen: 10053, target: 'dns:53' },
                { proto: 'tcp', bind: '::1', listen: 18082, target: 'v6:80' },
            ],
        }]
        const create = vi.mocked(api.caddyRouteCreate).mockResolvedValue({ success: true, payload: { index: 0 } })
        vi.mocked(api.caddyRouteSnapshot).mockResolvedValue({ success: true, payload: { revision: 'r1', routes: [] } })
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            wrapper.vm.show(null)
            await flushPromises()
            const text = wrapper.get<HTMLTextAreaElement>('textarea[placeholder="请输入上游地址"]')
            const host = () => wrapper.get('input[role="combobox"]')
            const port = () => wrapper.get<HTMLInputElement>('input[placeholder="请输入端口"]')
            await text.setValue('old:8888\nbackup:9000')
            await host().setValue('127.0.0.1')
            expect(text.element.value).toBe('127.0.0.1:8888\nbackup:9000')
            expect(wrapper.findAll('datalist option').map(o => o.attributes('value'))).toEqual(['18080', '18081'])
            const web = wrapper.findAll('[role="option"]').find(o => o.text().includes('18080'))
            assert(web)
            await web.trigger('click')
            expect(port().element.value).toBe('18080')
            await port().setValue('18081')
            expect(text.element.value).toBe('127.0.0.1:18081\nbackup:9000')
            await host().trigger('focus')
            const selected = wrapper.findAll('[role="option"][aria-selected="true"]')
            expect(selected).toHaveLength(1)
            expect(selected[0].text()).toContain('18081')
            await host().trigger('keydown', { key: 'Escape' })
            await text.setValue('[::1]:18082\nbackup:9000')
            expect(port().element.value).toBe('18082')
            const submit = () => wrapper.get('button.btn-indigo[aria-busy]').trigger('click')
            for (const value of ['0', '65536', '1.5', '']) {
                await port().setValue(value)
                await submit()
                await flushPromises()
                expect(create).not.toHaveBeenCalled()
            }
            await port().setValue('65535')
            expect(wrapper.get<HTMLTextAreaElement>('textarea[placeholder="请输入上游地址"]').element.value).toBe('[::1]:65535\nbackup:9000')
            await submit()
            await flushPromises()
            expect(create).toHaveBeenCalledExactlyOnceWith({
                handle: [{ handler: 'reverse_proxy', upstreams: [{ dial: '[::1]:65535' }, { dial: 'backup:9000' }] }],
            }, 'srv0', { index: 0, revision: 'r1' })
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('validates backup ports without rewriting Caddy dial placeholders or Unix sockets', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockImplementation(key => key === 'GET /api/docker/containers')
        vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: [] })
        const update = vi.mocked(api.caddyRouteUpdate).mockResolvedValue({ success: true })
        const dials = ['backend:{http.vars.port}', 'unix//run/app.sock', 'tcp6/[::1]:1']
        const handle = [{ handler: 'reverse_proxy', upstreams: dials.map(dial => ({ dial })) }]
        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string, ...args: unknown[]) => translate(key, 'zh-Hans', ...args) }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            wrapper.vm.show({ index: 2, handle }, 'srv1', 'r2')
            await flushPromises()
            expect(wrapper.get<HTMLInputElement>('input[placeholder="请输入端口"]').element.value).toBe('{http.vars.port}')
            const addresses = wrapper.get('textarea[placeholder="请输入上游地址"]')
            const submit = () => wrapper.get('button.btn-indigo[aria-busy]').trigger('click')
            await addresses.setValue([...dials.slice(0, 2), 'tcp6/[::1]:65536'].join('\n'))
            expect(wrapper.get('[role="alert"]').text()).toContain('第 3 行')
            await submit()
            expect(update).not.toHaveBeenCalled()
            await addresses.setValue(dials.join('\n'))
            expect(wrapper.find('[role="alert"]').exists()).toBe(false)
            await submit()
            await flushPromises()
            expect(update).toHaveBeenCalledExactlyOnceWith(2, { handle }, 'srv1', 'r2')
        } finally {
            wrapper.unmount()
        }
    })

    it('filters Caddy targets by node and network and retains the selected instance and port on Enter', async () => {
        clearUpstreamTargetCache()
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockReturnValue(true)
        portal.nodes = [
            { id: 'node-b-12345', name: '节点 B', status: 'active', hostname: 'host-b', os: 'linux', arch: 'amd64', createdAt: '', online: true, latency: 5, negotiated: true },
        ]
        vi.spyOn(api, 'caddyRouteSnapshot').mockResolvedValue({ success: true, payload: { revision: 'r1', routes: [] } })
        vi.spyOn(api, 'dockerContainerList').mockResolvedValue({
            success: true,
            payload: [{ id: 'l1', name: 'caddy-target', image: 'app:1', state: 'running', status: 'Up', ports: ['80/tcp'], networks: ['localnet', 'sdnet'], created: 1 }],
        })
        vi.spyOn(api, 'dockerNetworkList').mockResolvedValue({
            success: true,
            payload: [{ id: 'ov-shared', name: 'sdnet', driver: 'overlay', subnet: '10.0.1.0/24', scope: 'swarm' }],
        })
        vi.spyOn(api, 'swarmServiceList').mockResolvedValue({ success: true, payload: [] })
        vi.spyOn(api, 'nodeContainerList').mockResolvedValue({
            success: true,
            payload: [
                { id: 'r1', name: 'caddy-target', image: 'app:1', state: 'running', status: 'Up', ports: ['9000:8081/tcp', '8443/tcp'], networks: ['sdnet', 'devnet'], created: 1 },
                { id: 'r2', name: 'other-web', image: 'app:1', state: 'running', status: 'Up', ports: ['8082/tcp'], networks: ['sdnet'], created: 1 },
                { id: 'r3', name: 'isolated', image: 'app:1', state: 'running', status: 'Up', ports: [], networks: ['private'], created: 1 },
            ],
        })
        vi.spyOn(api, 'nodeNetworkList').mockResolvedValue({
            success: true,
            payload: [{ id: 'ov-shared', name: 'sdnet', driver: 'overlay', subnet: '10.0.1.0/24', scope: 'swarm' }],
        })

        const wrapper = mount(RouteEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, CodeEditor: true } },
        })
        try {
            wrapper.vm.show(null)
            await flushPromises()
            const host = wrapper.get('input[role="combobox"]')
            await host.trigger('focus')
            const list = wrapper.get('[role="listbox"]')
            const buttons = wrapper.get('[role="group"][aria-label="节点"]').findAll('button')
            expect(buttons.map(b => b.text())).toEqual(['全部', '本机 1', '节点 B 3'])
            expect(list.findAll('[role="option"]')).toHaveLength(3)
            const network = wrapper.get<HTMLSelectElement>('select[aria-label="网络"]')
            await network.setValue('sdnet')
            expect(list.findAll('[role="option"]')).toHaveLength(3)
            expect(list.text()).not.toContain('暂不可选的远程容器')
            await buttons[2].trigger('click')
            expect(network.element.value).toBe('')
            expect(Array.from(network.element.options, opt => opt.value)).toEqual(['', 'sdnet', 'devnet', 'private'])
            await network.setValue('private')
            expect(list.text()).toContain('暂不可选的远程容器')
            expect(list.findAll('[role="option"]')).toHaveLength(0)
            await network.setValue('devnet')
            expect(list.findAll('[role="option"]')).toHaveLength(1)
            expect(list.text()).not.toContain('other-web')
            expect(list.text()).not.toContain('暂不可选的远程容器')
            await list.get('[role="option"]').trigger('click')
            const upstreamTextarea = wrapper.get<HTMLTextAreaElement>('textarea[placeholder="请输入上游地址"]')
            expect(upstreamTextarea.element.value).toBe('caddy-target:8081')
            const port = wrapper.findAll<HTMLSelectElement>('select.input').find(s => s.element.value === '8081')
            expect(port).toBeDefined()
            await port?.setValue('8443')
            expect(upstreamTextarea.element.value).toBe('caddy-target:8443')
            await host.trigger('focus')
            await host.trigger('keydown', { key: 'Enter' })
            expect(host.attributes('aria-expanded')).toBe('false')
            expect(upstreamTextarea.element.value).toBe('caddy-target:8443')
            await host.trigger('focus')
            await wrapper.get('button[title="全部"]').trigger('click')
            const selected = wrapper.findAll('[role="option"][aria-selected="true"]')
            expect(selected).toHaveLength(1)
            expect(selected[0].text()).toContain(':8081')
            await wrapper.get('button[title="本机"]').trigger('click')
            await wrapper.get('[role="option"]').trigger('click')
            expect(upstreamTextarea.element.value).toBe('caddy-target:80')
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
