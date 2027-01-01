import { describe, it } from 'vitest'

import Client from '@/views/remote/ssh.vue'
import Credentials from '@/views/remote/credentials.vue'
import Hosts from '@/views/remote/hosts.vue'
import { expectVueComponents } from '../../support/component'

describe('views/remote', () => {
    it('exports all SSH pages', () => {
        expectVueComponents([Client, Credentials, Hosts])
    })
})
