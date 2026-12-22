import { afterEach, describe, expect, it, vi } from 'vitest'

import { consumeOIDCReturnTarget, saveOIDCReturnTarget } from '@/helper/oidc'

const now = 1_700_000_000_000

afterEach(() => window.sessionStorage.clear())

describe('helper/oidc', () => {
    it('saves and consumes a node-view return target once', () => {
        saveOIDCReturnTarget('/n/abcdefghij/', '#/local/monitor', now)

        expect(consumeOIDCReturnTarget('/', now + 1000)).toEqual({ href: '/n/abcdefghij/#/local/monitor' })
        expect(consumeOIDCReturnTarget('/', now + 1000)).toBeNull()
    })

    it.each(['abcdefghij', '%61bcdefghij'])('normalizes node ID %s and index.html under a deployment prefix', id => {
        saveOIDCReturnTarget(`/panel/n/${id}/index.html`, '#/docker/containers?tab=running', now)

        expect(consumeOIDCReturnTarget('/panel/', now + 1000)).toEqual({
            href: '/panel/n/abcdefghij/#/docker/containers?tab=running'
        })
    })

    it.each([
        ['/panel/index.html', '/panel/'],
        ['/panel/n/%61bcdefghij/', '/panel/n/abcdefghij/']
    ])('restores the hash route from %s in place at %s', (storedPath, callbackPath) => {
        saveOIDCReturnTarget(storedPath, '#/system/audit/logs', now)

        expect(consumeOIDCReturnTarget(callbackPath, now + 1000)).toEqual({ route: '/system/audit/logs' })
    })

    it('drops expired targets and malformed payloads', () => {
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
        ['/n/abcdefghij%/', '/'],
        ['/n/abcdefghij%2F/', '/'],
        ['/n/abcdefghij/../../etc', '/'],
        ['/n/abcdefghij/', '/panel/']
    ])('rejects untrusted target path %s from callback path %s', (targetPath, callbackPath) => {
        saveOIDCReturnTarget(targetPath, '#/local/monitor', now)
        expect(consumeOIDCReturnTarget(callbackPath, now + 1000)).toBeNull()
    })

    it('drops non-hash fragments', () => {
        saveOIDCReturnTarget('/n/abcdefghij/', '/local/monitor', now)
        expect(consumeOIDCReturnTarget('/', now + 1000)).toEqual({ href: '/n/abcdefghij/' })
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
