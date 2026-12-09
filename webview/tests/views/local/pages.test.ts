import { describe, it } from 'vitest'

import Explorer from '@/views/local/explorer.vue'
import Monitor from '@/views/local/monitor.vue'
import Process from '@/views/local/process.vue'
import Shell from '@/views/local/shell.vue'
import { expectVueComponents } from '../../support/component'

describe('views/local', () => {
    it('exports all local pages', () => {
        expectVueComponents([Explorer, Monitor, Process, Shell])
    })
})
