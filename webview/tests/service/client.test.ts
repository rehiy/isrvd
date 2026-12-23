import { AxiosError, AxiosHeaders, type AxiosInstance, type InternalAxiosRequestConfig } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import api from '@/service/api'
import { absUrl, http, interceptors, isHandledRequestError, wsUrl } from '@/service/client'

vi.unmock('@/service/api')

beforeEach(() => setActivePinia(createPinia()))
afterEach(() => setActivePinia(undefined))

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
            await api.sftpList('host-1', '/example')
            await api.sftpRead('host-1', '/example/text')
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

            const history = { id: 'id', name: 'container', since: 3600 }
            await api.monitorContainerHistory(history)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ params: history, timeout: 0 })
            await api.monitorContainerHistory(history, { signal, timeout: 10_000, inlineErrors: true })
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ params: history, signal, timeout: 10_000, inlineErrors: true })

            await expect(api.monitorContainerSample('id', AbortSignal.abort())).rejects.toMatchObject({ code: 'ERR_CANCELED' })
            expect(adapter).toHaveBeenCalledTimes(8)

            window.history.replaceState(null, '', '/n#/overview')
            await api.nodeHostInspect('target-node', signal)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ baseURL: '/n/target-node/api/', url: 'monitor/host' })
            await api.monitorSwarmInspect(300, '', signal)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ baseURL: '/api/', url: 'monitor/swarm' })
        } finally {
            defaults.adapter = original
            window.history.replaceState(null, '', originalUrl)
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
            await api.sftpUpload('host-1', '/example', new FormData(), progress, signal)
            expect(progress).toHaveBeenCalledWith(66)
            expect(adapter.mock.lastCall?.[0]).toMatchObject({ signal, params: { path: '/example' } })
            await api.overviewBootstrap(true)
            expect(adapter.mock.lastCall?.[0].headers.get('Cache-Control')).toBe('no-cache')
        } finally {
            defaults.adapter = original
        }
    })
})
