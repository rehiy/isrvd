import { describe, it } from 'vitest'

import MemberEditModal from '@/views/account/widget/member-edit-modal.vue'
import { expectVueComponent } from '../../../support/component'

describe('views/account/widget', () => {
    it('exports the member edit modal', () => {
        expectVueComponent(MemberEditModal, 'member-edit-modal.vue')
    })
})
