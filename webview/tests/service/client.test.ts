import { flushPromises } from '@vue/test-utils'
import { AxiosError, AxiosHeaders, type AxiosInstance, type InternalAxiosRequestConfig } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useLocaleStore } from '@/stores'

import api from '@/service/api'
import { absUrl, http, interceptors, isHandledRequestError, wsUrl } from '@/service/client'

import { LogStream } from '@/helper/log'

vi.unmock('@/service/api')

beforeEach(() => setActivePinia(createPinia()))
afterEach(() => setActivePinia(undefined))

function stubLogSource() {
    const source = Object.assign(new EventTarget(), { close: vi.fn(), onmessage: vi.fn<(event: MessageEvent) => void>() })
    vi.stubGlobal('EventSource', class { constructor() { return source } })
    return source
}

describe('service', () => {
    it('builds absolute and websocket urls from the base', () => {
        expect(absUrl('/docker/containers')).toContain('/docker/containers')
        const url = wsUrl('/api/shell')
        expect(url).toMatch(/^wss?:/)
        expect(url).toContain('lang=')
    })

    it('recognizes handled request errors', () => {
        expect(isHandledRequestError(undefined)).toBe(false)
        expect(isHandledRequestError(new Error('plain'))).toBe(false)
    })

    it('limits only selected reads and preserves targeted routing and cancellation', async () => {
        const adapter = vi.fn(async (config: InternalAxiosRequestConfig) => ({
            data: { success: true }, status: 200, statusText: 'OK', headers: {}, config
        }))
        const { defaults } = http as unknown as AxiosInstance
        const original = defaults.adapter
        const originalUrl = window.location.href
        defaults.adapter = adapter
        try {
            window.history.replaceState(null, '', '/panel/n/current-node/')
            const signal = new AbortController().signal
            await api.remoteSftpList('host-1', '/example')
            await api.remoteSftpRead('host-1', '/example/text')
            await api.overviewVersion()
            const now = vi.spyOn(Date, 'now').mockReturnValue(1_000)
            try {
                await api.overviewCurrentVersion(signal, 1_500)
            } finally {
                now.mockRestore()
            }
            await api.nodeHostInspect('', signal)
            await api.nodeHostInspect('target-node', signal)
            expect(adapter.mock.calls.map(([config]) => config.timeout)).toEqual([0, 0, 35_000, 500, 5_000, 5_000])
            expect(adapter.mock.calls[0]?.[0].baseURL).toBe('api/')
            expect(adapter.mock.calls[3]?.[0]).toMatchObject({ signal, params: { current: 1 } })
            expect(adapter.mock.calls[4]?.[0].baseURL).toBe('/panel/api/')
            expect(adapter.mock.calls[5]?.[0].baseURL).toBe('/panel/n/target-node/api/')

            await api.overviewVersion(signal, 'target-node')
            await api.nodeUpgradeProbe('target-node', signal)
            await api.overviewUpgrade(signal, 'target-node')
            await api.dockerContainerCreate({ image: 'example' }, signal, true, 'target-node')
            await api.overviewCurrentVersion(signal, undefined, 'target-node')
            for (const [config] of adapter.mock.calls.slice(-5)) {
                expect(config).toMatchObject({ baseURL: '/panel/n/target-node/api/', signal, inlineErrors: true })
            }
            expect(() => api.overviewUpgrade(signal, '..')).toThrow('Invalid upgrade target')
            await api.overviewUpgrade(signal, '')
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ baseURL: '/panel/api/', url: 'overview/upgrade' })
            await api.overviewUpgrade(signal)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ baseURL: 'api/' })

            const history = { id: 'id', name: 'container', since: 3600 }
            await api.monitorContainerHistory(history)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ params: history, timeout: 0 })
            await api.monitorContainerHistory(history, { signal, timeout: 10_000, inlineErrors: true })
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ params: history, signal, timeout: 10_000, inlineErrors: true })

            await expect(api.monitorContainerSample('id', AbortSignal.abort())).rejects.toMatchObject({ code: 'ERR_CANCELED' })
            expect(adapter).toHaveBeenCalledTimes(15)

            window.history.replaceState(null, '', '/n#/overview')
            await api.nodeHostInspect('target-node', signal)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ baseURL: '/n/target-node/api/', url: 'monitor/host' })
            await api.monitorSwarmInspect(300, '', signal)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ baseURL: '/api/', url: 'monitor/swarm' })
            await api.accountRouteList()
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ baseURL: 'api/', url: 'account/routes', timeout: 0 })
            expect(adapter.mock.lastCall?.[0]).not.toHaveProperty('inlineErrors')
        } finally {
            defaults.adapter = original
            window.history.replaceState(null, '', originalUrl)
        }
    })

    it.each([
        { status: 401, changeSession: false, clears: true },
        { status: 401, changeSession: true, clears: false },
        { status: 403, changeSession: false, clears: false },
        { status: 502, changeSession: false, clears: false },
    ])('checks the session after initial native SSE failure (HTTP $status, new session: $changeSession)', async ({ status, changeSession, clears }) => {
        const source = stubLogSource()
        const state = { token: 'fixture-token', sessionVersion: 0 }
        const showNotification = vi.fn()
        const clearAuth = vi.fn()
        const detach = interceptors(state, { showNotification, clearAuth })
        const { defaults } = http as unknown as AxiosInstance
        const original = defaults.adapter
        let rejectRequest!: () => void
        const adapter = vi.fn((config: InternalAxiosRequestConfig) => new Promise<never>((_, reject) => {
            rejectRequest = () => reject(new AxiosError('fixture', undefined, config, {}, {
                status, statusText: '', config, headers: new AxiosHeaders(), data: { success: false, message: 'request rejected' }
            }))
        }))
        defaults.adapter = adapter
        const stream = new LogStream()
        const onError = vi.fn()
        try {
            stream.start('docker/container/id/logs', state.token, onError)
            source.dispatchEvent(new Event('error'))
            source.dispatchEvent(new Event('error'))
            expect(stream.active).toBe(false)
            expect(source.close).toHaveBeenCalledOnce()
            expect(onError).toHaveBeenCalledExactlyOnceWith(useLocaleStore().t('实时日志连接失败'))
            expect(adapter).toHaveBeenCalledOnce()
            const config = adapter.mock.lastCall?.[0]
            expect(config).toMatchObject({ baseURL: 'api/', url: 'account/routes', timeout: 5_000, inlineErrors: true })
            expect(config?.headers.get('Authorization')).toBe('fixture-token')
            if (changeSession) {
                state.token = 'new-token'
                state.sessionVersion++
            }
            rejectRequest()
            await flushPromises()
            expect(showNotification).not.toHaveBeenCalled()
            expect(clearAuth).toHaveBeenCalledTimes(clears ? 1 : 0)
        } finally {
            stream.stop()
            defaults.adapter = original
            detach()
            vi.unstubAllGlobals()
        }
    })

    it.each([
        { event: new Event('end'), opened: false, key: '' },
        { event: new MessageEvent('error', { data: 'stream unavailable' }), opened: false, key: 'stream unavailable' },
        { event: new MessageEvent('error', { data: '' }), opened: false, key: '实时日志连接失败' },
        { event: new Event('error'), opened: true, key: '实时日志连接失败' },
    ])('does not check the session after $event.type (open: $opened, message: $key)', ({ event, opened, key }) => {
        const source = stubLogSource()
        const confirmSession = vi.spyOn(api, 'accountRouteList').mockResolvedValue({ success: true })
        const stream = new LogStream()
        const onError = vi.fn()
        try {
            stream.start('swarm/service/id/logs', 'fixture-token', onError)
            if (opened) {
                source.dispatchEvent(new Event('open'))
            }
            source.dispatchEvent(event)
            source.dispatchEvent(new Event('error'))
            expect(source.close).toHaveBeenCalledOnce()
            expect(confirmSession).not.toHaveBeenCalled()
            expect(onError.mock.calls).toEqual(key ? [[useLocaleStore().t(key)]] : [])
        } finally {
            stream.stop()
            confirmSession.mockRestore()
            vi.unstubAllGlobals()
        }
    })

    it('marks clipped log text without splitting a surrogate pair and keeps the state after an error', () => {
        const source = stubLogSource()
        const stream = new LogStream()
        const onError = vi.fn()
        const send = (data: string) => source.onmessage(new MessageEvent('message', { data }))
        const latest = 'a'.repeat(299_998)
        try {
            stream.start('docker/container/id/logs', 'fixture-token', onError)
            send(JSON.stringify(`😀${latest}`))
            expect(stream.content).toBe(`😀${latest}`)
            expect(stream.truncated).toBe(false)

            send(JSON.stringify('\r'))
            expect(stream.content).toBe(`${latest}\r`)
            expect(stream.truncated).toBe(true)
            send(JSON.stringify('\n'))
            expect(stream.content).toBe(`${latest}\r\n`)
            expect(stream.truncated).toBe(true)

            send('plain text is not a log event')
            expect(stream.content).toBe(`${latest}\r\n`)
            expect(stream.truncated).toBe(true)
            expect(source.close).toHaveBeenCalledOnce()
            expect(onError).toHaveBeenCalledExactlyOnceWith(useLocaleStore().t('实时日志连接失败'))
        } finally {
            stream.stop()
            vi.unstubAllGlobals()
        }
    })

    it('clears inline 401 sessions without a toast and reports only unexpected upgrade errors', async () => {
        const state = { token: 'fixture-token', sessionVersion: 0 }
        const showNotification = vi.fn()
        const clearAuth = vi.fn(() => {
            state.sessionVersion++
        })
        const detach = interceptors(state, { showNotification, clearAuth })
        const { defaults } = http as unknown as AxiosInstance
        const original = defaults.adapter
        const reject = (status: number, business = false) => {
            defaults.adapter = async config => {
                throw new AxiosError('fixture', undefined, config, {}, {
                    status, statusText: '', config, headers: new AxiosHeaders(), data: business ? { success: false, message: 'rejected' } : ''
                })
            }
        }
        const signal = new AbortController().signal
        try {
            reject(401)
            await expect(api.monitorContainerSample('id', signal)).rejects.toBeInstanceOf(AxiosError)
            expect(clearAuth).toHaveBeenCalledOnce()
            expect(showNotification).not.toHaveBeenCalled()
            await expect(api.accountLogin({ username: 'fixture', password: 'fixture' })).rejects.toBeInstanceOf(AxiosError)
            expect(clearAuth).toHaveBeenCalledOnce()
            expect(showNotification).toHaveBeenCalledOnce()
            showNotification.mockClear()

            reject(503)
            await expect(api.overviewCurrentVersion(signal)).rejects.toBeInstanceOf(AxiosError)
            await expect(api.dockerContainerCreate({ image: 'fixture' }, signal)).rejects.toBeInstanceOf(AxiosError)
            expect(showNotification).toHaveBeenCalledTimes(2)
            showNotification.mockClear()

            const pollVersion = () => api.overviewCurrentVersion(signal, Date.now() + 10_000)
            await expect(pollVersion()).rejects.toBeInstanceOf(AxiosError)
            await expect(api.overviewUpgrade(signal)).rejects.toBeInstanceOf(AxiosError)
            await expect(api.dockerContainerCreate({ image: 'fixture' }, signal, true)).rejects.toBeInstanceOf(AxiosError)
            expect(showNotification).not.toHaveBeenCalled()
            for (const status of [502, 503]) {
                reject(status, true)
                await expect(api.overviewUpgrade(signal)).rejects.toBeInstanceOf(AxiosError)
                await expect(api.dockerContainerCreate({ image: 'fixture' }, signal, true)).rejects.toBeInstanceOf(AxiosError)
                expect(showNotification.mock.calls).toEqual([['error', 'rejected'], ['error', 'rejected']])
                showNotification.mockClear()
                await expect(pollVersion()).rejects.toBeInstanceOf(AxiosError)
                expect(showNotification).not.toHaveBeenCalled()
            }
            reject(504, true)
            await expect(api.overviewUpgrade(signal)).rejects.toBeInstanceOf(AxiosError)
            expect(showNotification).not.toHaveBeenCalled()
        } finally {
            defaults.adapter = original
            detach()
        }
    })

    it('only silences retryable errors when rereading a saved config revision', async () => {
        const showNotification = vi.fn()
        const detach = interceptors({ token: 'fixture-token', sessionVersion: 0 }, { showNotification, clearAuth: vi.fn() })
        const { defaults } = http as unknown as AxiosInstance
        const original = defaults.adapter
        let status = 503
        defaults.adapter = async config => {
            throw new AxiosError('fixture', undefined, config, {}, {
                status, statusText: '', config, headers: new AxiosHeaders(), data: { success: false, message: 'config rejected' }
            })
        }
        try {
            await expect(api.systemConfig(undefined, true)).rejects.toBeInstanceOf(AxiosError)
            expect(showNotification).not.toHaveBeenCalled()
            await expect(api.systemConfig()).rejects.toBeInstanceOf(AxiosError)
            expect(showNotification).toHaveBeenCalledOnce()
            showNotification.mockClear()
            status = 500
            await expect(api.systemConfig(undefined, true)).rejects.toBeInstanceOf(AxiosError)
            expect(showNotification).toHaveBeenCalledExactlyOnceWith('error', 'config rejected')
        } finally {
            defaults.adapter = original
            detach()
        }
    })

    it('keeps upload progress and the config refresh policy inside the API', async () => {
        const progress = vi.fn()
        const signal = new AbortController().signal
        const adapter = vi.fn(async (config: InternalAxiosRequestConfig) => {
            config.onUploadProgress?.({ loaded: 2, total: 3, bytes: 2, lengthComputable: true })
            return { data: { success: true }, status: 200, statusText: 'OK', headers: {}, config }
        })
        const { defaults } = http as unknown as AxiosInstance
        const original = defaults.adapter
        defaults.adapter = adapter
        try {
            await api.remoteSftpUpload('host-1', '/example', new FormData(), progress, signal)
            expect(progress).toHaveBeenCalledWith(66)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ signal, params: { path: '/example' } })
            await api.overviewBootstrap(true)
            expect(adapter.mock.lastCall?.[0].headers.get('Cache-Control')).toBe('no-cache')
        } finally {
            defaults.adapter = original
        }
    })
})
