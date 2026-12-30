import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import api from '@/service/api'
import type { CronJob } from '@/service/types'
import JobEditModal from '@/views/cron/widget/job-edit-modal.vue'
import JobLogsModal from '@/views/cron/widget/job-logs-modal.vue'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({ default: { cronJobLogs: vi.fn(), cronJobUpdate: vi.fn() } }))

const job: CronJob = {
    id: 'first', name: 'First job', schedule: '* * * * *', type: 'SHELL', content: '', workDir: '',
    timeout: 0, enabled: true, registered: true, runtimeStatus: 'scheduled', description: '',
}

describe('views/cron/widget', () => {
    it('exports job edit and log modals', () => {
        expectVueComponents([JobEditModal, JobLogsModal])
    })

    it('saves a cleared timeout as zero and rejects invalid values', async () => {
        const update = vi.mocked(api.cronJobUpdate).mockResolvedValueOnce({ success: true })
        const wrapper = mount(JobEditModal, {
            attachTo: document.body,
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { CodeEditor: true } }
        })
        try {
            wrapper.vm.show({ ...job, content: 'echo ok', timeout: 60 })
            await flushPromises()
            const dialog = new DOMWrapper(document.body).get('[role="dialog"]')
            const timeout = dialog.get<HTMLInputElement>('input[type="number"]')
            const confirm = dialog.get<HTMLButtonElement>('button[type="submit"]').element
            expect(timeout.element.value).toBe('60')
            for (const value of ['-1', '1.5']) {
                await timeout.setValue(value)
                confirm.click()
            }
            expect(update).not.toHaveBeenCalled()

            await timeout.setValue('')
            confirm.click()
            await flushPromises()
            expect(update).toHaveBeenCalledExactlyOnceWith(job.id, expect.objectContaining({ timeout: 0 }))
            expect(wrapper.emitted('success')).toHaveLength(1)
        } finally {
            wrapper.unmount()
        }
    })

    it('cancels an in-flight refresh on close without overwriting a reopened log list', async () => {
        const logs = vi.mocked(api.cronJobLogs)
        let finish!: (result: Awaited<ReturnType<typeof api.cronJobLogs>>) => void
        const pending = new Promise<Awaited<ReturnType<typeof api.cronJobLogs>>>(resolve => { finish = resolve })
        logs.mockResolvedValue({ success: true, payload: { logs: [] } })
            .mockResolvedValueOnce({ success: true, payload: { logs: [] } })
            .mockReturnValueOnce(pending)
        const wrapper = mount(JobLogsModal, {
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await wrapper.vm.show(job)
            const refresh = () => wrapper.get<HTMLButtonElement>('button[aria-label="刷新"]')
            await refresh().trigger('click')
            expect(refresh().element.disabled).toBe(true)
            expect(refresh().attributes('aria-busy')).toBe('true')
            await refresh().trigger('click')
            expect(logs).toHaveBeenCalledTimes(2)
            const signal = logs.mock.lastCall?.[2]
            await wrapper.get('button[aria-label="关闭"]').trigger('click')
            expect(signal?.aborted).toBe(true)
            expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

            await wrapper.vm.show({ ...job, id: 'second', name: 'Second job' })
            finish({ success: true, payload: { logs: [{
                runId: 'old', jobId: job.id, jobName: job.name, startTime: '', endTime: '',
                duration: 0, success: true, output: '旧任务日志',
            }] } })
            await flushPromises()
            expect(refresh().element.disabled).toBe(false)
            expect(wrapper.text()).toContain('Second job')
            expect(wrapper.text()).not.toContain('旧任务日志')
        } finally {
            wrapper.unmount()
        }
    })
})
