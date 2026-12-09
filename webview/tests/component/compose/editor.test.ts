import { describe, it } from 'vitest'

import ComposeEditor from '@/component/compose/compose-editor.vue'
import RedeployModal from '@/component/compose/redeploy-modal.vue'
import { expectVueComponents } from '../../support/component'

describe('component/compose', () => {
    it('mounts exportable Vue components', () => {
        expectVueComponents([ComposeEditor, RedeployModal])
    })
})
