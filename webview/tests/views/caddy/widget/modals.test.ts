import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'

import BasicAuthEditModal from '@/views/caddy/widget/basic-auth-edit-modal.vue'
import CertDetailModal from '@/views/caddy/widget/cert-detail-modal.vue'
import RouteEditModal from '@/views/caddy/widget/route-edit-modal.vue'
import ServerEditModal from '@/views/caddy/widget/server-edit-modal.vue'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({
    default: {
        caddyBasicAuthUserCreate: vi.fn(),
        caddyBasicAuthSnapshot: vi.fn(),
        caddyRouteSnapshot: vi.fn(),
    },
}))

describe('views/caddy/widget', () => {
    it('exports Caddy edit widgets', () => {
        expectVueComponents([BasicAuthEditModal, CertDetailModal, RouteEditModal, ServerEditModal])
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
})
