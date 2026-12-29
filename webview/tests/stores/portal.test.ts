import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import api from '@/service/api'
import { localeMeta } from '@/locales'
import { useLocaleStore, usePortal } from '@/stores'

vi.mock('@/service/api', () => ({ default: { overviewBootstrap: vi.fn(), nodeList: vi.fn() } }))

beforeEach(() => setActivePinia(createPinia()))
afterEach(() => setActivePinia(undefined))

describe('stores', () => {
    it('aggregates domain stores behind usePortal', () => {
        const portal = usePortal()
        expect(portal.initialized).toBe(false)
        expect(portal.hasPerm).toBeTypeOf('function')
        expect(portal.hasPerm('docker')).toBe(false)
    })

    it('keeps only the last language when a lazy import finishes late', async () => {
        const portal = usePortal()
        const originalLang = document.documentElement.lang
        try {
            const first = portal.setLocale('ja')
            await portal.setLocale('zh-Hans')
            await first
            expect(portal.locale).toBe('zh-Hans')
            expect(localStorage.getItem('app-locale')).toBe('zh-Hans')
            expect(document.documentElement.lang).toBe('zh-CN')
        } finally {
            localStorage.removeItem('app-locale')
            document.documentElement.lang = originalLang
        }
    })

    it('keeps a stable store instance', () => {
        expect(usePortal()).toBe(usePortal())
    })

    it('discards stale password login settings while refreshing after logout', async () => {
        const bootstrap = vi.mocked(api.overviewBootstrap).mockResolvedValueOnce({
            success: true,
            payload: {
                auth: { mode: 'jwt', passwordDisabled: true, oidcEnabled: true, passkeyEnabled: false, passwordMinLength: 6 }
            }
        })
        const portal = usePortal()
        portal.setAuth({ authMode: 'jwt', token: 'fixture', username: 'alice' })
        portal.passwordDisabled = false

        const logout = portal.logout()
        expect(portal.token).toBeNull()
        expect(portal.passwordDisabled).toBeNull()
        expect(portal.initialized).toBe(false)
        await logout

        expect(bootstrap).toHaveBeenCalledOnce()
        expect(portal.initialized).toBe(true)
        expect(portal.passwordDisabled).toBe(true)
        expect(portal.oidcEnabled).toBe(true)
    })

    it('uses a fresh node snapshot after a write and disregards older reads', async () => {
        type Result = Awaited<ReturnType<typeof api.nodeList>>
        let completeOld!: (response: Result) => void
        const oldResponse = new Promise<Result>(resolve => {
            completeOld = resolve
        })
        const newNode: NonNullable<Result['payload']>[number] = {
            id: 'new-node', name: 'new', status: 'active', hostname: '', os: '', arch: '', createdAt: '',
            online: false, latency: 0, negotiated: false
        }
        const oldNode = { ...newNode, id: 'old-node', name: 'old' }
        const list = vi.mocked(api.nodeList).mockReset()
            .mockReturnValueOnce(oldResponse)
            .mockResolvedValueOnce({ success: true, payload: [newNode] })
            .mockRejectedValueOnce(new Error('request failed'))
        const portal = usePortal()
        const old = portal.nodeLoad()
        await portal.nodeRefreshAfterWrite()
        expect(list).toHaveBeenCalledTimes(2)
        expect(portal.nodes.map(node => node.id)).toEqual(['new-node'])
        expect(portal.nodesLoading).toBe(false)
        expect(portal.nodesLoadFailed).toBe(false)
        completeOld({ success: true, payload: [oldNode] })
        await old
        expect(portal.nodes.map(node => node.id)).toEqual(['new-node'])
        expect(portal.nodesLoadFailed).toBe(false)
        await portal.nodeLoad()
        expect(portal.nodesLoadFailed).toBe(true)
    })

    it.each(['getter', 'getItem', 'quota'] as const)('initializes and changes language when storage %s is blocked', async access => {
        const deny = () => {
            throw new DOMException('Storage denied', 'SecurityError')
        }
        if (access === 'getter') {
            vi.spyOn(window, 'localStorage', 'get').mockImplementation(deny)
        } else if (access === 'getItem') {
            vi.spyOn(Storage.prototype, 'getItem').mockImplementation(deny)
            vi.spyOn(Storage.prototype, 'setItem').mockImplementation(deny)
            vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(deny)
        } else {
            vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
                throw new DOMException('Storage full', 'QuotaExceededError')
            })
        }
        vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['ja-JP'])
        vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener: vi.fn() }))
        const bootstrap = vi.mocked(api.overviewBootstrap).mockReset().mockResolvedValue({ success: true })
        const originalLang = document.documentElement.lang
        try {
            const portal = usePortal()
            await useLocaleStore().initLocale()
            await portal.initialize()
            expect(bootstrap).toHaveBeenCalledOnce()
            expect(portal.initialized).toBe(true)
            expect(portal.locale).toBe('ja')
            expect(document.documentElement.lang).toBe(localeMeta('ja').tag)

            await portal.setLocale('en')
            expect(portal.locale).toBe('en')
            expect(document.documentElement.lang).toBe(localeMeta('en').tag)
        } finally {
            document.documentElement.lang = originalLang
        }
    })
})
