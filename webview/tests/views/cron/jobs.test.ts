import { describe, it } from 'vitest'

import Jobs from '@/views/cron/jobs.vue'
import { expectVueComponent } from '../../support/component'

describe('views/cron', () => {
    it('exports the jobs page', () => {
        expectVueComponent(Jobs, 'jobs.vue')
    })
})
