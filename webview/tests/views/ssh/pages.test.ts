import { describe, it } from 'vitest'

import Client from '@/views/ssh/client.vue'
import Credentials from '@/views/ssh/credentials.vue'
import Hosts from '@/views/ssh/hosts.vue'
import { expectVueComponents } from '../../support/component'

describe('views/ssh', () => {
    it('exports all SSH pages', () => {
        expectVueComponents([Client, Credentials, Hosts])
    })
})
