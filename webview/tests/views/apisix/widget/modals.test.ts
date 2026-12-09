import { describe, it } from 'vitest'

import ConsumerEditModal from '@/views/apisix/widget/consumer-edit-modal.vue'
import RouteEditModal from '@/views/apisix/widget/route-edit-modal.vue'
import UpstreamHostFields from '@/views/apisix/widget/upstream-host-fields.vue'
import WhitelistEditModal from '@/views/apisix/widget/whitelist-edit-modal.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/apisix/widget', () => {
    it('exports APISIX edit widgets', () => {
        expectVueComponents([ConsumerEditModal, RouteEditModal, UpstreamHostFields, WhitelistEditModal])
    })
})
