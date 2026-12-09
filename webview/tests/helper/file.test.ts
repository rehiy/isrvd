import { describe, expect, it } from 'vitest'

import { getFileIcon, getPreviewMimeType, getPreviewType, isEditableFile, isPreviewableFile } from '@/helper/file'

describe('isEditableFile', () => {
    it('defaults to editable for unknown or missing extensions', () => {
        expect(isEditableFile('README')).toBe(true)
        expect(isEditableFile('config.example')).toBe(true)
        expect(isEditableFile('')).toBe(false)
    })

    it('rejects known binary extensions and backup suffix chains', () => {
        expect(isEditableFile('image.png')).toBe(false)
        expect(isEditableFile('app.exe')).toBe(false)
        expect(isEditableFile('config.yml.bak')).toBe(true)
        expect(isEditableFile('image.png.bak.orig')).toBe(false)
    })

    it('honors the size limit', () => {
        expect(isEditableFile('a.txt', 101, 100)).toBe(false)
        expect(isEditableFile('a.txt', 100, 100)).toBe(true)
        expect(isEditableFile('a.txt', 101)).toBe(true)
    })
})

describe('preview helpers', () => {
    it.each([
        ['photo.jpg', 'image'],
        ['song.mp3', 'audio'],
        ['movie.mp4', 'video'],
        ['book.pdf', 'pdf'],
        ['script.sh', ''],
        ['', '']
    ])('classifies %s as %s', (filename, want) => {
        expect(getPreviewType(filename)).toBe(want)
        expect(isPreviewableFile(filename)).toBe(want !== '')
    })

    it('falls back to octet-stream for unknown mime', () => {
        expect(getPreviewMimeType('a.svg')).toBe('image/svg+xml')
        expect(getPreviewMimeType('a.unknown')).toBe('application/octet-stream')
    })
})

describe('getFileIcon', () => {
    it('uses folder and extension icons with a fallback', () => {
        expect(getFileIcon({ isDir: true, name: 'anything' })).toBe('fas fa-folder')
        expect(getFileIcon({ isDir: false, name: 'main.go' })).toBe('fas fa-file-code')
        expect(getFileIcon({ isDir: false, name: 'data.unknown' })).toBe('fas fa-file')
    })
})
