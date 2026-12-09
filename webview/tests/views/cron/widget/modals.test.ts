import { describe, it } from 'vitest'

import JobEditModal from '@/views/cron/widget/job-edit-modal.vue'
import JobLogsModal from '@/views/cron/widget/job-logs-modal.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/cron/widget', () => {
    it('exports job edit and log modals', () => {
        expectVueComponents([JobEditModal, JobLogsModal])
    })
})
