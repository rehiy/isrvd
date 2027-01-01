import { describe, it } from 'vitest'

import SSH from '@/views/remote/ssh.vue'
import Credentials from '@/views/remote/credentials.vue'
import Hosts from '@/views/remote/hosts.vue'
import RDP from '@/views/remote/rdp.vue'
import { expectVueComponents } from '../../support/component'

describe('views/remote', () => {
    it('exports all remote pages', () => {
        expectVueComponents([SSH, RDP, Credentials, Hosts])
    })
})
