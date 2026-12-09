import { describe, expect, it } from 'vitest'

import * as explorer from '@/component/explorer'
import * as helper from '@/component/explorer/helper'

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

    it('exports the shared panel', () => {
        expectVueComponent(Panel, 'panel.vue', { adapter: stubAdapter })
    })
})
