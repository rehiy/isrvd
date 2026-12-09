import { describe, it } from 'vitest'

import NodeActions from '@/views/node/widget/node-actions.vue'
import NodeCreateModal from '@/views/node/widget/node-create-modal.vue'
import NodePortmapModal from '@/views/node/widget/node-portmap-modal.vue'
import PortmapActions from '@/views/node/widget/portmap-actions.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/node/widget', () => {
    it('exports node actions and modals', () => {
        expectVueComponents([NodeActions, NodeCreateModal, NodePortmapModal, PortmapActions])
    })
})
