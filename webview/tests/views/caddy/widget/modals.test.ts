import { describe, it } from 'vitest'

import BasicAuthEditModal from '@/views/caddy/widget/basic-auth-edit-modal.vue'
import CertDetailModal from '@/views/caddy/widget/cert-detail-modal.vue'
import RouteEditModal from '@/views/caddy/widget/route-edit-modal.vue'
import ServerEditModal from '@/views/caddy/widget/server-edit-modal.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/caddy/widget', () => {
    it('exports Caddy edit widgets', () => {
        expectVueComponents([BasicAuthEditModal, CertDetailModal, RouteEditModal, ServerEditModal])
    })
})
