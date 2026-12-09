import { describe, expect, it } from 'vitest'

import { formatFileSize, formatHostPort, hexToRgba, joinPath, parseHostPort, stringColor } from '@/helper/format'

describe('parseHostPort', () => {
    it.each([
        ['', { host: '', port: '' }],
        ['[::1]:8080', { host: '::1', port: '8080' }],
        ['[::1]', { host: '::1', port: '' }],
        ['::1', { host: '::1', port: '' }],
        ['127.0.0.1:80', { host: '127.0.0.1', port: '80' }],
        ['hostname:80', { host: 'hostname', port: '80' }],
        ['hostname', { host: 'hostname', port: '' }],
        ['[broken', { host: '[broken', port: '' }],
        [' :8080 ', { host: ':8080', port: '' }]
    ])('parses %j', (input, want) => {
        expect(parseHostPort(input as string)).toEqual(want)
    })
})

describe('formatHostPort', () => {
    it.each([
        ['::1', '8080', '[::1]:8080'],
        ['[::1]', '8080', '[::1]:8080'],
        ['example.com', '80', 'example.com:80'],
        ['example.com', '', 'example.com'],
        ['', '80', '']
    ])('formats %s:%s', (host, port, want) => {
        expect(formatHostPort(host, port)).toBe(want)
    })
})

describe('format helpers', () => {
    it('formats file sizes', () => {
        expect(formatFileSize(0)).toBe('0 B')
        expect(formatFileSize(512)).toBe('512 B')
        expect(formatFileSize(2048)).toBe('2 KB')
        expect(formatFileSize(1536)).toBe('1.5 KB')
    })

    it('joins paths without double slashes', () => {
        expect(joinPath('/foo/', 'bar')).toBe('/foo/bar')
        expect(joinPath('/foo', '/bar/', 'baz')).toBe('/foo/bar/baz')
    })

    it('converts colors deterministically', () => {
        expect(hexToRgba('#0ea5e9', 0.4)).toBe('rgba(14,165,233,0.4)')
        expect(stringColor('abc')).toBe(stringColor('abc'))
        expect(stringColor('')).toMatch(/^#[0-9a-f]{6}$/)
    })
})
