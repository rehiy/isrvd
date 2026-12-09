import { describe, it } from 'vitest'

import BasicAuth from '@/views/caddy/basic-auth.vue'
import Certs from '@/views/caddy/certs.vue'
import Global from '@/views/caddy/global.vue'
import Raw from '@/views/caddy/raw.vue'
import Routes from '@/views/caddy/routes.vue'
import Servers from '@/views/caddy/servers.vue'
import { expectVueComponents } from '../../support/component'

describe('views/caddy', () => {
    it('exports all Caddy pages', () => {
        expectVueComponents([BasicAuth, Certs, Global, Raw, Routes, Servers])
    })
})
