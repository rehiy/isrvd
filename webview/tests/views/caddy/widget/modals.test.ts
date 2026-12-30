import { flushPromises, mount } from '@vue/test-utils'
import { AxiosError } from 'axios'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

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
        caddyBasicAuthSnapshot: vi.fn(),
        caddyRouteCreate: vi.fn(),
        caddyRouteSnapshot: vi.fn(),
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

    it('filters Caddy upstreams by node then network and counts each container once', async () => {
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
                { id: 'r1', name: 'caddy-target', image: 'app:1', state: 'running', status: 'Up', ports: ['9000:8081/tcp'], networks: ['sdnet', 'devnet'], created: 1 },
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
            await wrapper.get('input[role="combobox"]').trigger('focus')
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
            await wrapper.get('input[role="combobox"]').trigger('focus')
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
