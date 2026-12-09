import { describe, it } from 'vitest'

import Nodes from '@/views/node/nodes.vue'
import Portmaps from '@/views/node/portmaps.vue'
import { expectVueComponents } from '../../support/component'

describe('views/node', () => {
    it('exports node management pages', () => {
        expectVueComponents([Nodes, Portmaps])
    })
})
