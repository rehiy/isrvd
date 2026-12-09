import type { AxiosInstance, InternalAxiosRequestConfig } from 'axios'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import api from '@/service/api'
import { absUrl, http, isHandledRequestError, wsUrl } from '@/service/client'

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
            await api.nodeHostSample('', signal)
            await api.nodeHostSample('target-node', signal)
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
        } finally {
            defaults.adapter = original
            window.history.replaceState(null, '', originalUrl)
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
