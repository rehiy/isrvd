import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import type { ExplorerAdapter, FileInfo } from '@/component/explorer/types'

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

    it('rejects invalid permissions and submits a native preset', async () => {
        const chmod = vi.fn<ExplorerAdapter['chmod']>().mockResolvedValue(undefined)
        const file: FileInfo = { name: 'file', path: '/file', size: 0, mode: '-rw-r--r--', modeOctal: '644', modTime: 0, isDir: false }
        const adapter = {
            chmod, list: vi.fn(), download: vi.fn(), upload: vi.fn(), remove: vi.fn(), rename: vi.fn(),
            mkdir: vi.fn(), readFile: vi.fn(), writeFile: vi.fn(),
        } satisfies ExplorerAdapter
        const wrapper = mount(ChmodModal, {
            attachTo: document.body,
            global: { mocks: { $t: (key: string) => key } },
        })
        try {
            wrapper.vm.show(adapter, file)
            await flushPromises()
            const modal = new DOMWrapper(document.body).get('[role="dialog"]')
            const input = modal.get<HTMLInputElement>('input')
            const confirm = modal.get<HTMLButtonElement>('button[type="submit"]').element
            const presets = modal.findAll('form button[aria-pressed]')
            const selected = () => presets.find(preset => preset.attributes('aria-pressed') === 'true')
            expect(selected()).toBe(presets[1])
            await input.setValue('0644')
            expect(selected()).toBe(presets[1])
            expect(input.element.value).toBe('0644')
            await input.setValue('4755')
            expect(selected()).toBeUndefined()
            expect(input.attributes('aria-invalid')).toBe('false')
            await input.setValue('789')
            expect(selected()).toBeUndefined()
            expect(input.attributes('aria-invalid')).toBe('true')
            const help = document.getElementById(input.attributes('aria-describedby') ?? '')
            expect(help?.textContent).toContain('3 或 4 位八进制数，例如：644、0755')
            expect(confirm.disabled).toBe(true)
            await modal.get('form').trigger('submit')
            expect(chmod).not.toHaveBeenCalled()

            await presets[0].trigger('click')
            expect(input.element.value).toBe('755')
            expect(selected()).toBe(presets[0])
            expect(input.attributes('aria-invalid')).toBe('false')
            expect(confirm.disabled).toBe(false)
            expect(chmod).not.toHaveBeenCalled()
            confirm.click()
            await flushPromises()
            expect(chmod).toHaveBeenCalledExactlyOnceWith(file.path, '755')
            expect(wrapper.emitted('success')).toHaveLength(1)
        } finally {
            wrapper.unmount()
        }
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
