import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import api from '@/service/api'
import { useConfigStore, usePortal } from '@/stores'

import AuditLogs from '@/views/system/audit-logs.vue'
import Config from '@/views/system/config.vue'
import { expectVueComponents } from '../../support/component'

vi.mock('@/service/api', () => ({
    default: { systemAuditLogList: vi.fn().mockResolvedValue({ success: true, payload: [] }) },
}))

describe('views/system', () => {
    it('exports system pages', () => {
        expectVueComponents([AuditLogs, Config])
    })

    it('combines user selections, AI assistant exclusion, and keyword search in the audit log', async () => {
        const requests = [
            { username: 'alice', uri: '/api/first' },
            { username: 'alice', uri: '/api/copilot/agui?view=log' },
            { username: 'bob', uri: '/api/second' },
            { username: 'bob', uri: '/api/copilot/agui' },
            { username: 'hide-ai-assistant', uri: '/api/copilot/agui-other' },
        ]
        vi.mocked(api.systemAuditLogList).mockResolvedValueOnce({
            success: true,
            payload: requests.map(request => ({
                ...request, timestamp: '2026-01-01T00:00:00Z', method: 'POST', body: '',
                ip: '', statusCode: 200, success: true, duration: 1
            })),
        })
        const wrapper = mount(AuditLogs, {
            attachTo: document.body,
            global: { mocks: { $t: (key: string, count?: number) => key.replace('{0}', String(count)) }, stubs: { BaseModal: true, Teleport: true } },
        })
        try {
            await flushPromises()
            const uris = () => wrapper.findAll('.data-table-body code').map(cell => cell.text())
            expect(uris()).toEqual(requests.map(request => request.uri))

            const desktop = wrapper.get('.toolbar-desktop')
            const desktopTrigger = desktop.get('button.select-sm')
            expect(desktopTrigger.text()).toBe('所有用户')
            expect(desktop.find('[role="combobox"]').exists()).toBe(false)
            await desktopTrigger.trigger('click')
            const desktopFilter = () => desktop.get('[role="combobox"]')
            expect(document.activeElement).toBe(desktopFilter().element)
            await desktopFilter().setValue('ALICE')
            expect(desktop.findAll('[role="option"]').map(item => item.text())).toEqual(['alice'])
            await desktopFilter().setValue('')
            const option = (text: string) => {
                const match = desktop.findAll<HTMLLabelElement>('[role="option"]').find(item => item.text() === text)
                if (!match) {
                    throw new Error(`Missing audit filter option: ${text}`)
                }
                return match
            }
            const firstOption = desktop.get<HTMLElement>('[role="option"]').element
            firstOption.scrollIntoView = vi.fn()
            await desktopFilter().trigger('keydown', { key: 'ArrowDown' })
            await flushPromises()
            expect(desktopFilter().attributes('aria-activedescendant')).toBe(firstOption.id)
            await desktopFilter().trigger('keydown', { key: 'Enter' })
            expect(uris()).toEqual(['/api/first', '/api/second', '/api/copilot/agui-other'])
            expect(desktopTrigger.text()).toBe('不看 AI 助手')

            expect(option('不看 AI 助手').attributes('data-selected')).toBe('true')
            expect(option('不看 AI 助手').find('.select-item-corner').exists()).toBe(true)
            option('alice').element.click()
            await wrapper.vm.$nextTick()
            expect(uris()).toEqual(['/api/first'])
            option('bob').element.click()
            await wrapper.vm.$nextTick()
            expect(uris()).toEqual(['/api/first', '/api/second'])
            expect(desktopTrigger.text()).toBe('选中的 3 项')
            expect(desktop.find('.btn-tag-remove').exists()).toBe(false)

            const search = desktop.get('[data-page-search]')
            await search.setValue('second')
            expect(uris()).toEqual(['/api/second'])
            await search.setValue('')

            const desktopClear = desktop.get('button[aria-label="清空已选项"]')
            await desktopFilter().trigger('keydown', { key: 'Tab' })
            expect(document.activeElement).toBe(desktopClear.element)
            await desktopClear.trigger('keydown', { key: 'Tab', shiftKey: true })
            expect(document.activeElement).toBe(desktopFilter().element)
            await desktopFilter().trigger('keydown', { key: 'Tab' })
            await desktopClear.trigger('keydown', { key: 'Escape' })
            expect(desktopTrigger.attributes('aria-expanded')).toBe('false')
            expect(document.activeElement).toBe(desktopTrigger.element)

            const mobile = wrapper.get('.mobile-search')
            const mobileTrigger = mobile.get('button.select-sm')
            expect(mobileTrigger.text()).toBe('选中的 3 项')
            await mobileTrigger.trigger('click')
            expect(mobile.get('.select-footer').text()).toContain('3')
            await mobile.get('button[aria-label="清空已选项"]').trigger('click')
            expect(document.activeElement).toBe(mobile.get('[role="combobox"]').element)
            expect(mobileTrigger.text()).toBe('所有用户')
            expect(uris()).toEqual(requests.map(request => request.uri))
        } finally {
            wrapper.unmount()
        }
    })

    it('keeps the request body preview as the details button text in both layouts', async () => {
        const body = '{"name":"demo"}'
        vi.mocked(api.systemAuditLogList).mockResolvedValueOnce({
            success: true,
            payload: [{ username: 'preview', uri: '/api/example', timestamp: '2026-01-01T00:00:00Z', method: 'POST', body, ip: '', statusCode: 200, success: true, duration: 1 }],
        })
        const wrapper = mount(AuditLogs, {
            global: { mocks: { $t: (key: string) => key }, stubs: { BaseModal: true, Teleport: true } },
        })
        try {
            await flushPromises()
            for (const layout of ['.data-table-body', '.card-list-mobile']) {
                const button = wrapper.get(`${layout} button[title="查看详情"]`)
                expect(button.text()).toBe(body)
                expect(button.attributes('aria-label')).toBeUndefined()
                expect(button.element.firstElementChild?.matches('.fa-circle-info[aria-hidden="true"]')).toBe(true)
            }
            await wrapper.get('.card-list-mobile button[title="查看详情"]').trigger('click')
            expect(wrapper.get('base-modal-stub').attributes('subtitle')).toBe('POST /api/example')
        } finally {
            wrapper.unmount()
        }
    })

    it('enables the save buttons only when there are unsaved changes and no request is running', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const config = useConfigStore(pinia)
        config.loaded = true
        const wrapper = mount(Config, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key, $route: { name: 'config-service' } }, stubs: { RouterView: true } },
        })
        try {
            const buttons = () => wrapper.findAll<HTMLButtonElement>('button[type="submit"]')
            expect(buttons()).toHaveLength(2)
            expect(buttons().map(button => button.element.disabled)).toEqual([true, true])

            config.allowedOriginsText = 'https://example.com'
            await wrapper.vm.$nextTick()
            expect(buttons().map(button => button.element.disabled)).toEqual([false, false])

            config.saving = true
            await wrapper.vm.$nextTick()
            expect(buttons().map(button => button.element.disabled)).toEqual([true, true])
            config.saving = false

            config.allowedOriginsText = ''
            await wrapper.vm.$nextTick()
            expect(buttons().map(button => button.element.disabled)).toEqual([true, true])
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
