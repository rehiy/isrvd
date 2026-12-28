import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import NodeActions from '@/views/node/widget/node-actions.vue'
import NodeCreateModal from '@/views/node/widget/node-create-modal.vue'
import NodePortmapModal from '@/views/node/widget/node-portmap-modal.vue'
import PortmapActions from '@/views/node/widget/portmap-actions.vue'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({ default: { nodeCreate: vi.fn(), nodeContainerList: vi.fn(), nodeList: vi.fn(), nodePortMapUpdate: vi.fn() } }))

describe('views/node/widget', () => {
    it('exports node actions and modals', () => {
        expectVueComponents([NodeActions, NodeCreateModal, NodePortmapModal, PortmapActions])
    })

    it('shows both install commands without tabs and copies the edited center URL', async () => {
        const node = { id: 'node-id', name: 'web-01', status: 'pending' as const, hostname: '', os: '', arch: '', createdAt: '', online: false, latency: 0, negotiated: false }
        const create = vi.mocked(api.nodeCreate).mockResolvedValue({ success: true, payload: { node, token: 'test-token' } })
        const writeText = vi.fn().mockResolvedValue(undefined)
        vi.stubGlobal('navigator', { languages: ['en'], clipboard: { writeText } })
        const execCommand = vi.fn(() => true)
        const originalExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand')
        Object.defineProperty(document, 'execCommand', { configurable: true, value: execCommand })
        const wrapper = mount(NodeCreateModal, {
            attachTo: document.body,
            global: {
                plugins: [createPinia()],
                mocks: { $t: (key: string) => key },
                stubs: { Teleport: true }
            }
        })
        try {
            wrapper.vm.show()
            await wrapper.vm.$nextTick()
            expect(wrapper.find('input[type="url"]').exists()).toBe(false)
            await wrapper.get('form input').setValue(' web-01 ')
            await wrapper.get('form').trigger('submit')
            await flushPromises()
            expect(create).toHaveBeenCalledExactlyOnceWith({ name: 'web-01' })
            expect(wrapper.emitted('success')).toHaveLength(1)

            const dialog = wrapper.get('[role="dialog"]')
            const address = dialog.get<HTMLInputElement>('input[type="url"]')
            const sections = dialog.findAll('section')
            const buttons = dialog.findAll<HTMLButtonElement>('section h2 + button')
            const previews = dialog.findAll('section > pre')
            expect(address.element.value).toBe(window.location.origin)
            expect(dialog.findAll('[role="tablist"], [role="tab"], [role="tabpanel"]')).toHaveLength(0)
            expect(sections.map(section => section.get('h2').text())).toEqual(['裸机安装', 'Docker 安装'])
            expect(previews).toHaveLength(2)
            expect(buttons).toHaveLength(2)
            for (const preview of previews) {
                expect(preview.text()).toContain(`ISRVD_CENTER_URL='${window.location.origin}'`)
            }

            for (const invalid of ['', 'ftp://center.example.com', 'https://center.example.com/path', 'https://center.example.com?', 'https://center.example.com#', 'https://user@center.example.com']) {
                await address.setValue(invalid)
                expect(address.attributes('aria-invalid')).toBe('true')
                for (const preview of previews) {
                    expect(preview.get('strong').text()).toBe('<center-url>')
                }
                for (const button of buttons) {
                    expect(button.element.disabled).toBe(true)
                    await button.trigger('click')
                }
            }
            expect(writeText).not.toHaveBeenCalled()

            await address.setValue(' https://[2001:db8::10]:8443/ ')
            const command = "export ISRVD_MODE=agent\nexport ISRVD_CENTER_URL='https://[2001:db8::10]:8443'\nexport ISRVD_NODE_TOKEN='test-token'\nbash <(curl -sL https://isrvd.rehiy.com/install/) install"
            expect(address.attributes('aria-invalid')).toBe('false')
            expect(previews.map(preview => preview.text())).toEqual([command, `${command} --docker`])
            for (const button of buttons) {
                expect(button.element.disabled).toBe(false)
                await button.trigger('click')
                expect(button.attributes('title')).toBe('已复制')
            }
            expect(writeText.mock.calls).toEqual([[command], [`${command} --docker`]])
            expect(sections.map(section => section.get('[role="status"]').text())).toEqual(['裸机安装 · 已复制', 'Docker 安装 · 已复制'])

            await address.setValue('https://old.example.com')
            expect(buttons.every(button => button.attributes('title') === '复制命令')).toBe(true)
            expect(sections.every(section => section.get('[role="status"]').text() === '')).toBe(true)
            let rejectOldCopy!: (reason: DOMException) => void
            writeText.mockImplementationOnce(() => new Promise<void>((_, reject) => { rejectOldCopy = reject }))
            await buttons[0].trigger('click')
            expect(writeText).toHaveBeenLastCalledWith(expect.stringContaining("ISRVD_CENTER_URL='https://old.example.com'"))

            await address.setValue('https://%65xample.com')
            const updatedCommand = command.replace('https://[2001:db8::10]:8443', 'https://example.com')
            expect(previews.map(preview => preview.text())).toEqual([updatedCommand, `${updatedCommand} --docker`])
            await buttons[1].trigger('click')
            expect(writeText).toHaveBeenLastCalledWith(`${updatedCommand} --docker`)
            rejectOldCopy(new DOMException('Clipboard permission denied', 'NotAllowedError'))
            await flushPromises()
            expect(execCommand).not.toHaveBeenCalled()
            expect(buttons.map(button => button.attributes('title'))).toEqual(['复制命令', '已复制'])
        } finally {
            wrapper.unmount()
            create.mockRestore()
            vi.unstubAllGlobals()
            if (originalExecCommand) {
                Object.defineProperty(document, 'execCommand', originalExecCommand)
            } else {
                Reflect.deleteProperty(document, 'execCommand')
            }
        }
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

    it.each([
        ['18080', '127.0.0.1:18080'],
        [' web-b:80 ', 'web-b:80'],
    ])('saves the manually entered target %j as %j without loading containers', async (input, target) => {
        const pinia = createPinia()
        const hasPerm = vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const existing = { proto: 'tcp' as const, bind: '127.0.0.1', listen: 20022, target: '127.0.0.1:22' }
        const node = { id: 'node-b-12345', name: '节点 B', status: 'active' as const, hostname: 'host-b', os: 'linux', arch: 'amd64', createdAt: '', online: true, latency: 10, negotiated: true, portmaps: [existing] }
        const list = vi.mocked(api.nodeList).mockResolvedValue({ success: true, payload: [node] })
        const update = vi.mocked(api.nodePortMapUpdate)
        const wrapper = mount(NodePortmapModal, {
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string) => key },
                stubs: { Teleport: true },
            },
        })
        try {
            wrapper.vm.show([node])
            await wrapper.vm.$nextTick()
            expect(wrapper.find('input[role="combobox"]').exists()).toBe(false)
            await wrapper.get('#portmap-listen').setValue(20080)
            await wrapper.get('#portmap-target').setValue(input)
            await wrapper.get('form').trigger('submit')
            await flushPromises()
            expect(api.nodeContainerList).not.toHaveBeenCalled()
            expect(update).toHaveBeenCalledExactlyOnceWith(node.id, {
                expected_portmaps: [existing],
                portmaps: [existing, { proto: 'tcp', bind: '127.0.0.1', listen: 20080, target }],
            })
            expect(wrapper.emitted('success')).toHaveLength(1)
        } finally {
            wrapper.unmount()
            hasPerm.mockRestore()
            list.mockReset()
            update.mockClear()
        }
    })
})
