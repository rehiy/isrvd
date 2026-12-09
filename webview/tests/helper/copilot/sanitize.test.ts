import { describe, expect, it } from 'vitest'

import { sanitizeCopilotValue } from '@/helper/copilot/sanitize'

describe('sanitizeCopilotValue', () => {
    it('masks sensitive keys', () => {
        const value = {
            password: 'p',
            apiKey: 'x',
            private_key: 'y',
            key: 'z',
            authorization: 'Bearer token',
            name: 'visible'
        }
        expect(sanitizeCopilotValue(value)).toEqual({
            password: '••••••',
            apiKey: '••••••',
            private_key: '••••••',
            key: '••••••',
            authorization: '••••••',
            name: 'visible'
        })
    })

    it('masks PEM private key blocks inside strings', () => {
        const pem = '-----BEGIN RSA PRIVATE KEY-----abc\n-----END RSA PRIVATE KEY-----'
        expect(sanitizeCopilotValue(`prefix ${pem} suffix`)).toBe('prefix •••••• suffix')
    })

    it('recurses into arrays and nested objects without mutating the input', () => {
        const input = { list: [{ token: 't' }, { url: 'https://example.invalid/a?key=value' }], count: 2 }
        const snapshot = structuredClone(input)
        expect(sanitizeCopilotValue(input)).toEqual({
            list: [{ token: '••••••' }, { url: 'https://example.invalid/a?key=value' }],
            count: 2
        })
        expect(input).toEqual(snapshot)
    })

    it('passes through primitives and null', () => {
        expect(sanitizeCopilotValue(null)).toBeNull()
        expect(sanitizeCopilotValue(42)).toBe(42)
        expect(sanitizeCopilotValue(true)).toBe(true)
        expect(sanitizeCopilotValue('plain')).toBe('plain')
    })
})
