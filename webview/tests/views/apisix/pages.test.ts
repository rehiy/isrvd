import { describe, it } from 'vitest'

import Consumers from '@/views/apisix/consumers.vue'
import PluginConfigs from '@/views/apisix/plugin-configs.vue'
import Routes from '@/views/apisix/routes.vue'
import SSLs from '@/views/apisix/ssls.vue'
import Upstreams from '@/views/apisix/upstreams.vue'
import Whitelist from '@/views/apisix/whitelist.vue'
import { expectVueComponents } from '../../support/component'

describe('views/apisix', () => {
    it('exports all APISIX pages', () => {
        expectVueComponents([Consumers, PluginConfigs, Routes, SSLs, Upstreams, Whitelist])
    })
})
