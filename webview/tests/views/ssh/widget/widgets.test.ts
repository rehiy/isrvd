import { describe, it } from 'vitest'

import CredentialEditModal from '@/views/ssh/widget/credential-edit-modal.vue'
import HostEditModal from '@/views/ssh/widget/host-edit-modal.vue'
import SftpPanel from '@/views/ssh/widget/sftp-panel.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/ssh/widget', () => {
    it('exports SSH forms and the SFTP panel', () => {
        expectVueComponents([CredentialEditModal, HostEditModal, SftpPanel])
    })
})
