import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'

import * as explorer from '@/component/explorer'
import * as helper from '@/component/explorer/helper'

import type { ExplorerAdapter } from '@/component/explorer/types'
import Panel from '@/component/explorer/panel.vue'
import { expectVueComponent } from '../../support/component'
import { stubAdapter } from '../../support/fixtures'

describe('component/explorer', () => {
    it('exposes the shared panel and normalizes remote listings', () => {
        expect(explorer.ExplorerPanel).toBe(Panel)
        const result = helper.remoteListResult({
            path: '/data/',
            files: [{ name: 'a.txt', size: 12, mode: '-rw-r--r--', modTime: '', isDir: false, linkTarget: 'b.txt' }]
        })
        expect(result.path).toBe('/data/')
        expect(result.files[0].path).toBe('/data/a.txt')
        expect(result.files[0].modeOctal).toBe('644')
        expect(result.files[0].isLink).toBe(true)
    })

    it('selects visible files in both views without clearing filtered-out selections', async () => {
        const files = ['a.txt', 'b.txt', 'c.log'].map(name => ({
            name, path: '/' + name, size: 10, mode: '-rw-r--r--', modeOctal: '644', modTime: '', isDir: false,
        }))
        const adapter = { ...stubAdapter as unknown as ExplorerAdapter, can: { remove: true }, list: async () => ({ path: '/', files }) }
        const wrapper = mount(Panel, {
            props: { adapter, showMobileView: true, showBatchOps: true, showSearch: true },
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await flushPromises()
            const selectAll = wrapper.get<HTMLInputElement>('thead input')
            expect(selectAll.attributes('aria-label')).toBe('选择全部可见文件')
            expect(selectAll.element.indeterminate).toBe(false)
            await wrapper.findAll('.card-list-mobile input')[2].setValue(true)
            expect(selectAll.element.indeterminate).toBe(true)
            const search = wrapper.get('.page-search-input')
            await search.setValue('.txt')
            expect(selectAll.element.indeterminate).toBe(false)
            await selectAll.setValue(true)
            expect(selectAll.element.checked).toBe(true)
            expect(selectAll.element.indeterminate).toBe(false)
            expect(wrapper.get('.btn-danger').text()).toContain('3')
            expect(wrapper.findAll('.card-list-mobile input:checked')).toHaveLength(2)
            await selectAll.setValue(false)
            expect(wrapper.findAll('tbody input:checked')).toHaveLength(0)
            await search.setValue('')
            expect(selectAll.element.indeterminate).toBe(true)
            expect(wrapper.findAll('tbody input:checked')).toHaveLength(1)
            expect(wrapper.findAll('tbody tr')[2].text()).toContain('c.log')
            expect(wrapper.findAll('tbody tr')[2].get<HTMLInputElement>('input').element.checked).toBe(true)
        } finally {
            wrapper.unmount()
        }
    })

    it('uses the same action icons in desktop and mobile layouts', async () => {
        const files = ['docs', 'a.txt', 'b.zip'].map((name, index) => ({
            name, path: '/' + name, size: 10, mode: '-rw-r--r--', modeOctal: '644', modTime: '', isDir: index === 0,
        }))
        const adapter = {
            ...stubAdapter as unknown as ExplorerAdapter,
            can: { mkdir: true, createFile: true, rename: true, zip: true, unzip: true, readFile: true, writeFile: true },
            list: async () => ({ path: '/', files }),
        }
        const wrapper = mount(Panel, {
            props: { adapter, showMobileView: true, showBatchOps: true },
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await flushPromises()
            expect(wrapper.findAll('button .fa-folder-plus')).toHaveLength(2)
            expect(wrapper.findAll('button .fa-file-circle-plus')).toHaveLength(2)
            for (const layout of ['.table-actions', '.card-actions']) {
                for (const [label, icon] of [['编辑', 'fa-pen'], ['压缩', 'fa-file-zipper'], ['解压', 'fa-box-open'], ['重命名 / 移动', 'fa-pen-to-square']]) {
                    const action = wrapper.findAll(`${layout} button`).find(button => button.attributes('title') === label || button.text() === label)
                    expect(action?.find(`.${icon}`).exists(), `${layout}: ${label}`).toBe(true)
                }
            }
            await wrapper.get('thead input').setValue(true)
            const batchMove = wrapper.findAll('button').filter(button => button.text().startsWith('移动 ') || button.attributes('title') === '移动 {0} 项')
            expect(batchMove).toHaveLength(2)
            for (const button of batchMove) {
                expect(button.find('.fa-file-export').exists()).toBe(true)
            }
        } finally {
            wrapper.unmount()
        }
    })

    it('exports the shared panel', () => {
        expectVueComponent(Panel, 'panel.vue', { adapter: stubAdapter })
    })
})
