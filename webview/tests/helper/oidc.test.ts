import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { consumeOIDCReturnTarget, isCrossPathReturn, saveOIDCReturnTarget } from '@/helper/oidc'

beforeEach(() => {
    window.sessionStorage.clear()
})

afterEach(() => {
    window.sessionStorage.clear()
    vi.restoreAllMocks()
})

describe('helper/oidc', () => {
    it('saves and consumes a node-view return target once', () => {
        const now = 1_700_000_000_000
        saveOIDCReturnTarget('/n/abcdefghij/', '#/local/monitor', now)

        const target = consumeOIDCReturnTarget('/', now + 1000)
        expect(target).toEqual({ pathname: '/n/abcdefghij/', hash: '#/local/monitor' })
        if (!target) {
            throw new Error('expected return target')
        }
        expect(isCrossPathReturn(target, '/')).toBe(true)
        expect(isCrossPathReturn(target, '/n/abcdefghij/')).toBe(false)
        expect(consumeOIDCReturnTarget('/', now + 1000)).toBeNull()
    })

    it('supports subpath deployments and index.html normalization', () => {
        const now = 1_700_000_000_000
        saveOIDCReturnTarget('/panel/n/abcdefghij/index.html', '#/docker/containers?tab=running', now)

        const target = consumeOIDCReturnTarget('/panel/', now + 1000)
        expect(target).toEqual({
            pathname: '/panel/n/abcdefghij/',
            hash: '#/docker/containers?tab=running'
        })
        if (!target) {
            throw new Error('expected return target')
        }
        expect(isCrossPathReturn(target, '/panel/')).toBe(true)
    })

    it('restores same-path center routes without cross-path navigation', () => {
        const now = 1_700_000_000_000
        saveOIDCReturnTarget('/panel/index.html', '#/system/audit/logs', now)

        const target = consumeOIDCReturnTarget('/panel/', now + 1000)
        expect(target).toEqual({ pathname: '/panel/', hash: '#/system/audit/logs' })
        if (!target) {
            throw new Error('expected return target')
        }
        expect(isCrossPathReturn(target, '/panel/')).toBe(false)
    })

    it('drops expired targets and malformed payloads', () => {
        const now = 1_700_000_000_000
        saveOIDCReturnTarget('/n/abcdefghij/', '#/local/monitor', now)
        expect(consumeOIDCReturnTarget('/', now + 15 * 60 * 1000)).toBeNull()

        window.sessionStorage.setItem('isrvd-oidc-return', '{invalid-json')
        expect(consumeOIDCReturnTarget('/', now)).toBeNull()
        expect(window.sessionStorage.getItem('isrvd-oidc-return')).toBeNull()
    })

    it.each([
        ['/other/n/abcdefghij/', '/'],
        ['//evil.example/n/abcdefghij/', '/'],
        ['https://evil.example/n/abcdefghij/', '/'],
        ['/n/short/', '/'],
        ['/n/abcdefghij/../../etc', '/'],
        ['/n/abcdefghij/', '/panel/']
    ])('rejects untrusted target path %s from callback path %s', (targetPath, callbackPath) => {
        const now = 1_700_000_000_000
        saveOIDCReturnTarget(targetPath, '#/local/monitor', now)
        expect(consumeOIDCReturnTarget(callbackPath, now + 1000)).toBeNull()
    })

    it('drops non-hash fragments', () => {
        const now = 1_700_000_000_000
        saveOIDCReturnTarget('/n/abcdefghij/', '/local/monitor', now)
        expect(consumeOIDCReturnTarget('/', now + 1000)).toEqual({
            pathname: '/n/abcdefghij/',
            hash: ''
        })
    })

    it('degrades gracefully when sessionStorage is blocked', () => {
        const blocked = new DOMException('Blocked', 'SecurityError')
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
            throw blocked
        })
        vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
            throw blocked
        })

        expect(() => saveOIDCReturnTarget('/n/abcdefghij/', '#/local/monitor')).not.toThrow()
        expect(consumeOIDCReturnTarget('/')).toBeNull()
    })
})
