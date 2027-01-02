import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { expect, it, vi } from 'vitest'

import VNCPage from '@/views/remote/vnc.vue'

const clients = vi.hoisted(() => [] as EventTarget[])
vi.mock('@novnc/novnc', () => ({
    default: class extends EventTarget {
        constructor() {
            super()
            clients.push(this)
        }

        disconnect() {
            this.dispatchEvent(new CustomEvent('disconnect', { detail: { clean: true } }))
        }
    }
}))
vi.mock('@/service/api', () => ({
    default: {
        remoteHostInspect: async () => ({
            payload: { protocol: 'vnc', addr: 'desktop.example.invalid:5900', name: 'Test desktop' }
        })
    }
}))

it('handles failed setup and reconnects after a manual disconnect', async () => {
    const wrapper = mount(VNCPage, {
        global: { plugins: [createPinia()], mocks: { $route: { params: { id: 'fixture' } }, $t: (key: string) => key } }
    })
    const connect = () => wrapper.get('button[aria-label="连接"]').trigger('click')
    try {
        await flushPromises()
        expect(clients).toHaveLength(1)
        clients[0].dispatchEvent(new CustomEvent('disconnect', { detail: { clean: true } }))
        await flushPromises()
        expect(wrapper.get('[role="status"]').text()).toContain('远程桌面连接失败')

        await connect()
        await flushPromises()
        clients[1].dispatchEvent(new Event('connect'))
        await flushPromises()
        expect(wrapper.find('button[aria-label="全屏"]').exists()).toBe(true)
        await wrapper.get('button[aria-label="断开连接"]').trigger('click')
        expect(wrapper.find('[role="status"]').exists()).toBe(false)
        await connect()
        await flushPromises()
        expect(clients).toHaveLength(3)
    } finally {
        wrapper.unmount()
    }
})
