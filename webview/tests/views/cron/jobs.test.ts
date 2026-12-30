import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CronJob } from '@/service/types'
import Jobs from '@/views/cron/jobs.vue'

import { expectVueComponent } from '../../support/component'

vi.mock('@/service/api', () => ({ default: { cronJobList: vi.fn(), cronTypeList: vi.fn(), cronJobStatusPatch: vi.fn() } }))

describe('views/cron', () => {
    it('exports the jobs page', () => {
        vi.mocked(api.cronTypeList).mockResolvedValue({ success: true, payload: { types: [] } })
        vi.mocked(api.cronJobList).mockResolvedValue({ success: true, payload: { jobs: [] } })
        expectVueComponent(Jobs, 'jobs.vue')
    })

    it('keeps runtime status separate from the next action in both layouts', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        portal.permissions = ['PATCH /api/cron/jobs/:id']
        const enabled: CronJob = {
            id: 'enabled', name: 'Enabled job', schedule: '0 * * * *', type: 'SHELL', content: '', workDir: '',
            timeout: 0, enabled: true, registered: true, runtimeStatus: 'scheduled', description: ''
        }
        const disabled: CronJob = {
            ...enabled, id: 'disabled', name: 'Disabled job', enabled: false, registered: false, runtimeStatus: 'disabled'
        }
        vi.mocked(api.cronTypeList).mockResolvedValue({ success: true, payload: { types: [] } })
        vi.mocked(api.cronJobList).mockResolvedValue({ success: true, payload: { jobs: [enabled, disabled] } })
        const patch = vi.mocked(api.cronJobStatusPatch).mockResolvedValue({ success: true })
        const wrapper = mount(Jobs, {
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string) => key },
                stubs: { PageSearch: true, JobEditModal: true, JobLogsModal: true }
            }
        })
        try {
            await flushPromises()
            for (const selector of ['tbody', '.card-list-mobile']) {
                const layout = wrapper.get(selector)
                expect(layout.text()).toContain('调度中')
                expect(layout.text()).toContain('已禁用')
                const disable = layout.get('button[aria-label="禁用"]')
                const enable = layout.get('button[aria-label="启用"]')
                expect(disable.classes()).toContain('btn-icon-amber')
                expect(enable.classes()).toContain('btn-icon-emerald')
                patch.mockClear()
                await disable.trigger('click')
                await flushPromises()
                await enable.trigger('click')
                await flushPromises()
                expect(patch.mock.calls).toEqual([['enabled', false], ['disabled', true]])
            }
        } finally {
            wrapper.unmount()
        }
    })
})
