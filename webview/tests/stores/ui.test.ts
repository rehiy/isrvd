import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useUIStore } from '@/stores/ui'

beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
})

afterEach(() => {
    vi.useRealTimers()
    setActivePinia(undefined)
})

describe('stores/ui notifications', () => {
    it('merges repeated messages into one notification with a count and delayed close', () => {
        const ui = useUIStore()
        ui.showNotification('error', '请求失败')
        ui.showNotification('error', '请求失败')
        expect(ui.notifications).toHaveLength(1)
        expect(ui.notifications[0].count).toBe(2)

        vi.advanceTimersByTime(5000)
        expect(ui.notifications).toHaveLength(1)
        expect(ui.notifications[0].count).toBe(2)

        ui.showNotification('error', '请求失败')
        expect(ui.notifications).toHaveLength(1)
        expect(ui.notifications[0].count).toBe(3)

        vi.advanceTimersByTime(9999)
        expect(ui.notifications).toHaveLength(1)
        vi.advanceTimersByTime(1)
        expect(ui.notifications).toHaveLength(0)
    })

    it('keeps different messages or types as separate notifications', () => {
        const ui = useUIStore()
        ui.showNotification('error', '请求失败')
        ui.showNotification('success', '请求失败')
        ui.showNotification('error', '保存成功')
        expect(ui.notifications.map(n => [n.type, n.message, n.count])).toEqual([
            ['error', '请求失败', 1],
            ['success', '请求失败', 1],
            ['error', '保存成功', 1]
        ])
    })

    it('closes a single notification after the base delay and cancels its timer when cleared', () => {
        const ui = useUIStore()
        ui.showNotification('success', '保存成功')
        vi.advanceTimersByTime(4999)
        expect(ui.notifications).toHaveLength(1)
        vi.advanceTimersByTime(1)
        expect(ui.notifications).toHaveLength(0)

        ui.showNotification('success', '保存成功')
        ui.clearNotification(ui.notifications[0].id)
        vi.advanceTimersByTime(10000)
        expect(ui.notifications).toHaveLength(0)
    })
})
