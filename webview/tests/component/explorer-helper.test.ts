import { describe, expect, it } from 'vitest'

import { remoteListResult } from '@/component/explorer/helper'

describe('remoteListResult', () => {
    it('returns an empty result for missing payloads', () => {
        expect(remoteListResult()).toEqual({ path: '', files: [] })
        expect(remoteListResult(null)).toEqual({ path: '', files: [] })
        expect(remoteListResult({ path: '/tmp' })).toEqual({ path: '/tmp', files: [] })
    })

    it('builds child paths from trailing-slash normalized base', () => {
        const got = remoteListResult({
            path: '/var/data//',
            files: [
                { name: 'a.txt', size: 12, mode: '-rw-r--r--', modTime: 1, isDir: false, isLink: false },
                { name: 'dir', size: 0, mode: 'drwxr-xr-x', modTime: 2, isDir: true, isLink: false }
            ]
        })
        expect(got.path).toBe('/var/data//')
        expect(got.files.map(file => file.path)).toEqual(['/var/data/a.txt', '/var/data/dir'])
        expect(got.files.map(file => file.modeOctal)).toEqual(['644', '755'])
    })

    it('marks links from either flag or linkTarget and handles short modes', () => {
        const got = remoteListResult({
            path: '',
            files: [
                { name: 'link', size: 0, mode: 'bad', modTime: 0, isDir: false, isLink: true },
                { name: 'target', size: 0, mode: 'bad', modTime: 0, isDir: false, isLink: false, linkTarget: '/elsewhere' }
            ]
        })
        expect(got.files.map(file => file.isLink)).toEqual([true, true])
        expect(got.files.map(file => file.modeOctal)).toEqual(['', ''])
        expect(got.files[0].path).toBe('/link')
    })
})
