import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { useConfigStore, usePortal } from '@/stores'

import AuditLogs from '@/views/system/audit-logs.vue'
import Config from '@/views/system/config.vue'
import { expectVueComponents } from '../../support/component'

describe('views/system', () => {
    it('exports system pages', () => {
        expectVueComponents([AuditLogs, Config])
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
