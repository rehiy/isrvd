import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'

import NodeActions from '@/views/node/widget/node-actions.vue'
import NodeCreateModal from '@/views/node/widget/node-create-modal.vue'
import NodePortmapModal from '@/views/node/widget/node-portmap-modal.vue'
import PortmapActions from '@/views/node/widget/portmap-actions.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/node/widget', () => {
    it('exports node actions and modals', () => {
        expectVueComponents([NodeActions, NodeCreateModal, NodePortmapModal, PortmapActions])
    })

    it('shows only the forwarding security warning in the footer and keeps field examples in the form', async () => {
        const wrapper = mount(NodePortmapModal, {
            global: {
                plugins: [createPinia()],
                mocks: { $t: (key: string) => key },
                stubs: { Teleport: true }
            }
        })
        try {
            wrapper.vm.show([])
            await wrapper.vm.$nextTick()
            const footer = wrapper.get('.modal-footer')
            const note = footer.get('.modal-footer-note-text')
            const form = wrapper.get('form')
            const warning = '转发的连接不经过 isrvd 认证'
            expect(note.findAll('p')).toHaveLength(1)
            expect(note.get('p').text()).toContain(warning)
            expect(note.find('.modal-warning').exists()).toBe(false)
            expect(form.text()).not.toContain(warning)
            expect(form.findAll('button').map(button => button.text())).toEqual(['TCP', 'UDP'])
            expect(form.text()).toContain('20022')
            expect(footer.get('button[type="submit"]').attributes('form')).toBe(form.attributes('id'))
        } finally {
            wrapper.unmount()
        }
    })
})
