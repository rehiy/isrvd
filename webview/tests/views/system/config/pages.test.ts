import { describe, it } from 'vitest'

import Alert from '@/views/system/config/alert.vue'
import Auth from '@/views/system/config/auth.vue'
import Gateway from '@/views/system/config/gateway.vue'
import Integrations from '@/views/system/config/integrations.vue'
import Metrics from '@/views/system/config/metrics.vue'
import Service from '@/views/system/config/service.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/system/config', () => {
    it('exports all config groups', () => {
        expectVueComponents([Alert, Auth, Gateway, Integrations, Metrics, Service])
    })
})
