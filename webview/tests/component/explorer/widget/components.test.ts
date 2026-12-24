import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'

import type { ExplorerAdapter } from '@/component/explorer/types'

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

    it('renders nested upload entries and handles clearing canceled uploads', async () => {
        const file = new File(['test'], 'nested.txt')
        const wrapper = mount(Upload, {
            props: { adapter: { can: {} } as ExplorerAdapter, currentPath: '/' },
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key } },
        })
        try {
            await wrapper.setData({ uploadNodes: [{
                type: 'dir', name: 'folder', destDir: '/', expanded: true, cancelled: true,
                children: [{
                    type: 'file', name: file.name, size: file.size, destDir: '/folder', file,
                    percent: 0, done: false, error: '', cancelled: true,
                }],
            }] })
            expect(wrapper.text()).toContain('nested.txt')
            const clearButtons = wrapper.findAll('button:has(.fa-broom)')
            expect(clearButtons).toHaveLength(1)
            await clearButtons[0].trigger('click')
            expect(wrapper.text()).not.toContain('folder')
            expect(wrapper.text()).not.toContain('nested.txt')
        } finally {
            wrapper.unmount()
        }
    })

    it('exports upload helpers', () => {
        expect(uploadSSH.shouldIgnoreUploadEntry('.DS_Store')).toBe(true)
        expect(uploadSSH.flattenUploadTree).toBeTypeOf('function')
    })
})
