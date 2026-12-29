import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import NotificationManager from '@/component/notification.vue'
import { useUIStore } from '@/stores/ui'

beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
})
afterEach(() => {
    vi.useRealTimers()
    setActivePinia(undefined)
})

describe('component/notification', () => {
    it('uses semantic styles and announcement roles for each notification type', async () => {
        const ui = useUIStore()
        ui.showNotification('success', '已保存')
        ui.showNotification('error', '请求失败')
        const wrapper = mount(NotificationManager, {
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true } }
        })
        try {
            expect(wrapper.get('.notification[data-type="success"] [role="status"]').text()).toBe('已保存')
            const error = wrapper.get('.notification[data-type="error"]')
            expect(error.get('[role="alert"]').text()).toBe('请求失败')
            await error.get('button[aria-label="关闭"]').trigger('click')
            expect(wrapper.find('.notification[data-type="error"]').exists()).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })

    it('shows the repeat count only when a notification was merged', async () => {
        const ui = useUIStore()
        ui.showNotification('error', '请求失败')
        const wrapper = mount(NotificationManager, {
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true } }
        })
        try {
            expect(wrapper.text()).toContain('请求失败')
            expect(wrapper.find('.notification-count').exists()).toBe(false)

            ui.showNotification('error', '请求失败')
            await wrapper.vm.$nextTick()
            expect(wrapper.text()).toContain('请求失败')
            expect(wrapper.get('.notification-count').text()).toBe('2')
        } finally {
            wrapper.unmount()
        }
    })
})
