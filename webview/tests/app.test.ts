import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, onTestFinished, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { saveOIDCReturnTarget } from '@/helper/oidc'

import App from '@/app.vue'

vi.mock('@/service/api', () => ({
    default: {
        accountOIDCExchange: vi.fn()
    }
}))

const loadAssistant = vi.hoisted(() => vi.fn())
vi.mock('@/component/copilot/index.vue', () => {
    loadAssistant()
    return { default: { template: '<div data-assistant />' } }
})

const nodePath = '/n/node-demo-01/'
const nodeHash = '#/local/monitor'
const session = { username: 'alice', token: 'jwt-token' }

afterEach(() => {
    window.sessionStorage.clear()
    window.localStorage.clear()
})

const mockCallback = (search = '?oidc_code=one-time-code') => {
    const replace = vi.fn()
    vi.stubGlobal('location', { pathname: '/', search, hash: '', replace })
    vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})
    return replace
}

const mockExchange = () => vi.mocked(api.accountOIDCExchange).mockResolvedValueOnce({ success: true, payload: session })

const mountApp = () => {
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
                $route: { path: '/overview', fullPath: '/overview', meta: {} },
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
    onTestFinished(() => wrapper.unmount())
    return { wrapper, portal, initialize, refresh, showNotification, routerReplace }
}

it('closes the Copilot sidebar before opening mobile navigation', async () => {
    const { wrapper, portal } = mountApp()
    portal.setAuth({ authMode: 'jwt', ...session })
    portal.permissionsLoaded = true
    vi.spyOn(portal, 'hasPerm').mockReturnValue(true)
    const toggle = vi.fn(() => portal.copilot.bindSidebar({ isOpen: false, toggle }))
    portal.copilot.bindSidebar({ isOpen: true, toggle })
    await wrapper.vm.$nextTick()
    const button = wrapper.get('button[aria-controls="app-navigation"]')
    await button.trigger('click')
    expect(toggle).toHaveBeenCalledOnce()
    expect(portal.copilot.sidebarOpen).toBe(false)
    expect(button.attributes('aria-expanded')).toBe('true')
})

it('loads the assistant on first use and drops it when the session changes', async () => {
    const { wrapper, portal } = mountApp()
    portal.setAuth({ authMode: 'jwt', ...session })
    portal.permissionsLoaded = true
    vi.spyOn(portal, 'hasPerm').mockReturnValue(true)
    await flushPromises()
    expect(loadAssistant).not.toHaveBeenCalled()
    const button = wrapper.get('button[title="AI 助手"]')
    await button.trigger('click')
    await vi.waitFor(() => expect(wrapper.find('[data-assistant]').exists()).toBe(true))
    expect(loadAssistant).toHaveBeenCalledOnce()
    const toggle = vi.fn()
    portal.copilot.bindSidebar({ isOpen: true, toggle })
    await wrapper.vm.$nextTick()
    await button.trigger('click')
    expect(toggle).toHaveBeenCalledOnce()
    portal.clearAuth()
    await wrapper.vm.$nextTick()
    expect(wrapper.find('[data-assistant]').exists()).toBe(false)
})

describe('App OIDC callback return target', () => {
    it('redirects back to the original node view and hash after OIDC exchange', async () => {
        saveOIDCReturnTarget(nodePath, nodeHash)
        const replace = mockCallback()
        mockExchange()

        const { initialize, refresh, routerReplace } = mountApp()
        await flushPromises()
        expect(api.accountOIDCExchange).toHaveBeenCalledExactlyOnceWith({ code: 'one-time-code' })
        expect(window.localStorage.getItem('app-token')).toBe(session.token)
        expect(window.localStorage.getItem('app-username')).toBe(session.username)
        expect(replace).toHaveBeenCalledExactlyOnceWith(nodePath + nodeHash)
        expect(refresh).not.toHaveBeenCalled()
        expect(initialize).not.toHaveBeenCalled()
        expect(routerReplace).not.toHaveBeenCalled()
        expect(window.sessionStorage.getItem('isrvd-oidc-return')).toBeNull()
    })

    it.each(['app-token', 'app-username'])('keeps the new session on the center when %s cannot be saved', async key => {
        saveOIDCReturnTarget(nodePath, nodeHash)
        const replace = mockCallback()
        const setItem = Storage.prototype.setItem
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(function (this: Storage, name, value) {
            if (this === window.localStorage && name === key) {
                throw new DOMException('Storage is full', 'QuotaExceededError')
            }
            setItem.call(this, name, value)
        })
        mockExchange()

        const { portal, initialize, refresh, routerReplace } = mountApp()
        await flushPromises()
        expect(portal.username).toBe(session.username)
        expect(portal.token).toBe(session.token)
        expect(window.localStorage.getItem(key)).toBeNull()
        expect(replace).not.toHaveBeenCalled()
        expect(routerReplace).not.toHaveBeenCalled()
        expect(refresh).toHaveBeenCalledOnce()
        expect(initialize).not.toHaveBeenCalled()
    })

    it('restores the center hash route in place when returning to the same path', async () => {
        saveOIDCReturnTarget('/', '#/docker/containers?tab=running')
        const replace = mockCallback()
        mockExchange()

        const { initialize, refresh, routerReplace } = mountApp()
        await flushPromises()
        expect(replace).not.toHaveBeenCalled()
        expect(routerReplace).toHaveBeenCalledExactlyOnceWith('/docker/containers?tab=running')
        expect(refresh).toHaveBeenCalledOnce()
        expect(initialize).not.toHaveBeenCalled()
    })

    it('clears the stored return target when OIDC callback reports an error', async () => {
        saveOIDCReturnTarget(nodePath, nodeHash)
        const replace = mockCallback('?oidc_error=login_failed')

        const { initialize, refresh, showNotification } = mountApp()
        await flushPromises()
        expect(showNotification).toHaveBeenCalledExactlyOnceWith('error', '登录失败')
        expect(replace).not.toHaveBeenCalled()
        expect(refresh).not.toHaveBeenCalled()
        expect(initialize).toHaveBeenCalledOnce()
        expect(window.sessionStorage.getItem('isrvd-oidc-return')).toBeNull()
    })
})
