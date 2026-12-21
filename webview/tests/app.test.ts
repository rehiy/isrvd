import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { saveOIDCReturnTarget } from '@/helper/oidc'

import App from '@/app.vue'

vi.mock('@/service/api', () => ({
    default: {
        accountOIDCExchange: vi.fn()
    }
}))

beforeEach(() => {
    window.sessionStorage.clear()
    window.localStorage.clear()
})

afterEach(() => {
    window.sessionStorage.clear()
    window.localStorage.clear()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
})

const mountApp = (routePath = '/overview') => {
    const pinia = createPinia()
    const portal = usePortal(pinia)
    const initialize = vi.spyOn(portal, 'initialize').mockResolvedValue()
    const refresh = vi.spyOn(portal, 'refresh').mockResolvedValue(true)
    const showNotification = vi.spyOn(portal, 'showNotification').mockImplementation(() => '')
    const routerReplace = vi.fn().mockResolvedValue(undefined)
    const wrapper = mount(App, {
        global: {
            plugins: [pinia],
            mocks: {
                $t: (key: string) => key,
                $route: { path: routePath, fullPath: routePath, meta: {} },
                $router: { replace: routerReplace }
            },
            stubs: {
                ConfirmModal: true,
                LocaleSwitch: true,
                NavigationBar: true,
                NotificationManager: true,
                ToolbarLinks: true,
                UserMenu: true,
                AuthLogin: true,
                RouterView: true,
                Copilot: true,
                NodeSwitcher: true
            }
        }
    })
    return { wrapper, portal, initialize, refresh, showNotification, routerReplace }
}

describe('App OIDC callback return target', () => {
    it('redirects back to the original node view and hash after OIDC exchange', async () => {
        saveOIDCReturnTarget('/n/node-demo-01/', '#/local/monitor')
        const replace = vi.fn()
        vi.stubGlobal('location', {
            pathname: '/',
            search: '?oidc_code=one-time-code',
            hash: '',
            replace
        })
        vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})
        vi.mocked(api.accountOIDCExchange).mockResolvedValueOnce({
            success: true,
            payload: { username: 'alice', token: 'jwt-token' }
        })

        const { wrapper, initialize, refresh, routerReplace } = mountApp()
        try {
            await flushPromises()
            expect(api.accountOIDCExchange).toHaveBeenCalledExactlyOnceWith({ code: 'one-time-code' })
            expect(window.localStorage.getItem('app-token')).toBe('jwt-token')
            expect(window.localStorage.getItem('app-username')).toBe('alice')
            expect(replace).toHaveBeenCalledExactlyOnceWith('/n/node-demo-01/#/local/monitor')
            expect(refresh).not.toHaveBeenCalled()
            expect(initialize).not.toHaveBeenCalled()
            expect(routerReplace).not.toHaveBeenCalled()
            expect(window.sessionStorage.getItem('isrvd-oidc-return')).toBeNull()
        } finally {
            wrapper.unmount()
        }
    })

    it('restores the center hash route in place when returning to the same path', async () => {
        saveOIDCReturnTarget('/', '#/docker/containers?tab=running')
        const replace = vi.fn()
        vi.stubGlobal('location', {
            pathname: '/',
            search: '?oidc_code=center-code',
            hash: '',
            replace
        })
        vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})
        vi.mocked(api.accountOIDCExchange).mockResolvedValueOnce({
            success: true,
            payload: { username: 'alice', token: 'jwt-token' }
        })

        const { wrapper, initialize, refresh, routerReplace } = mountApp('/overview')
        try {
            await flushPromises()
            expect(replace).not.toHaveBeenCalled()
            expect(routerReplace).toHaveBeenCalledExactlyOnceWith('/docker/containers?tab=running')
            expect(refresh).toHaveBeenCalledOnce()
            expect(initialize).not.toHaveBeenCalled()
        } finally {
            wrapper.unmount()
        }
    })

    it('clears the stored return target when OIDC callback reports an error', async () => {
        saveOIDCReturnTarget('/n/node-demo-01/', '#/local/monitor')
        const replace = vi.fn()
        vi.stubGlobal('location', {
            pathname: '/',
            search: '?oidc_error=login_failed',
            hash: '',
            replace
        })
        vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})

        const { wrapper, initialize, refresh, showNotification } = mountApp()
        try {
            await flushPromises()
            expect(showNotification).toHaveBeenCalledExactlyOnceWith('error', '登录失败')
            expect(replace).not.toHaveBeenCalled()
            expect(refresh).not.toHaveBeenCalled()
            expect(initialize).toHaveBeenCalledOnce()
            expect(window.sessionStorage.getItem('isrvd-oidc-return')).toBeNull()
        } finally {
            wrapper.unmount()
        }
    })
})
