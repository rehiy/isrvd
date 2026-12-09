import { describe, expect, it } from 'vitest'

import ChmodModal from '@/component/explorer/widget/chmod-modal.vue'
import CreateModal from '@/component/explorer/widget/create-modal.vue'
import DeleteModal from '@/component/explorer/widget/delete-modal.vue'
import Upload from '@/component/explorer/widget/upload.vue'
import * as uploadSSH from '@/component/explorer/widget/upload-ssh'
import { expectVueComponents } from '../../../support/component'

describe('component/explorer/widget', () => {
    it('exports explorer widgets', () => {
        expectVueComponents([ChmodModal, CreateModal, DeleteModal, Upload])
    })

    it('exports upload helpers', () => {
        expect(uploadSSH.shouldIgnoreUploadEntry('.DS_Store')).toBe(true)
        expect(uploadSSH.flattenUploadTree).toBeTypeOf('function')
    })
})
