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
    it('shows the repeat count only when a notification was merged', async () => {
        const ui = useUIStore()
        ui.showNotification('error', '请求失败')
        const wrapper = mount(NotificationManager, {
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true } }
        })
        try {
            expect(wrapper.text()).toContain('请求失败')
            expect(wrapper.text()).not.toContain('×')

            ui.showNotification('error', '请求失败')
            await wrapper.vm.$nextTick()
            expect(wrapper.text()).toContain('请求失败×2')
        } finally {
            wrapper.unmount()
        }
    })
})
