import { describe, it } from 'vitest'

import AuditLogs from '@/views/system/audit-logs.vue'
import Config from '@/views/system/config.vue'
import { expectVueComponents } from '../../support/component'

describe('views/system', () => {
    it('exports system pages', () => {
        expectVueComponents([AuditLogs, Config])
    })
})
