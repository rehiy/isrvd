import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { consumeOIDCReturnTarget } from '@/helper/oidc'
import { loginWithPasskey, PasskeyLocalError } from '@/helper/webauthn'

import LocaleSwitch from '@/component/locale-switch.vue'
import Login from '@/views/account/login.vue'

vi.mock('@/service/api', () => ({
    default: {
        accountLogin: vi.fn(),
        accountPasskeyLoginBegin: vi.fn(),
        accountPasskeyLoginFinish: vi.fn()
    }
}))

afterEach(() => vi.unstubAllGlobals())

describe('views/account', () => {
    it('distinguishes a browser credential refusal from an already-notified request error', async () => {
        setActivePinia(createPinia())
        vi.stubGlobal('PublicKeyCredential', class {})
        const get = vi.fn().mockRejectedValue(new DOMException('Browser refused the request', 'NotAllowedError'))
        vi.stubGlobal('navigator', { languages: ['zh-CN'], credentials: { get } })
        const begin = vi.mocked(api.accountPasskeyLoginBegin).mockReset()
        const networkError = new Error('request failed')
        begin.mockRejectedValueOnce(networkError).mockResolvedValueOnce({
            success: true, payload: { sessionId: 'fixture', options: { publicKey: { challenge: 'AA' } } }
        })
        await expect(loginWithPasskey()).rejects.toBe(networkError)
        expect(get).not.toHaveBeenCalled()
        await expect(loginWithPasskey()).rejects.toBeInstanceOf(PasskeyLocalError)
        expect(api.accountPasskeyLoginFinish).not.toHaveBeenCalled()
    })
    it.each([['admin', true], ['custom-password', false]])('redirects to change password only after signing in with the default password (%s)', async (password, shouldRedirect) => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        portal.passwordDisabled = false
        const refresh = vi.spyOn(portal, 'refresh').mockResolvedValue(true)
        const push = vi.fn()
        vi.mocked(api.accountLogin).mockResolvedValueOnce({ success: true, payload: { username: 'admin', token: 'fixture' } })
        const wrapper = mount(Login, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key, $router: { push } } }
        })
        try {
            await wrapper.get('#username').setValue('admin')
            await wrapper.get('#password').setValue(password)
            await wrapper.get('form').trigger('submit')
            expect(refresh).toHaveBeenCalledOnce()
            if (shouldRedirect) {
                expect(push).toHaveBeenCalledExactlyOnceWith('/account/password')
            } else {
                expect(push).not.toHaveBeenCalled()
            }
        } finally {
            wrapper.unmount()
            portal.clearAuth()
        }
    })
    it('keeps the password form hidden until the server enables it', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        const wrapper = mount(Login, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key } }
        })
        try {
            expect(wrapper.find('form').exists()).toBe(false)
            expect(wrapper.text()).toContain('加载失败，请刷新重试')

            portal.passwordDisabled = true
            portal.passkeyEnabled = true
            portal.oidcEnabled = true
            await wrapper.vm.$nextTick()
            expect(wrapper.find('form, .form-divider').exists()).toBe(false)
            expect(wrapper.get('button.btn-emerald').text()).toBe('使用 Passkey 登录')
            expect(wrapper.get('button.btn-indigo').text()).toBe('使用 OIDC 登录')
        } finally {
            wrapper.unmount()
        }
    })
    it('keeps the OIDC button label while submitting and resets it on page restore', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        portal.oidcEnabled = true
        portal.oidcLoginLabel = 'Single sign-on'
        await portal.setLocale('ja')
        const assign = vi.fn()
        const location = new URL('https://app.example.test/panel/n/node-demo-01/#/local/monitor')
        vi.stubGlobal('location', Object.assign(location, { assign }))
        const wrapper = mount(Login, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key } }
        })
        try {
            const oidc = wrapper.get('button.btn-indigo')
            expect(oidc.text()).toBe('Single sign-on')
            await oidc.trigger('click')
            await oidc.trigger('click')
            expect(assign).toHaveBeenCalledExactlyOnceWith('https://app.example.test/panel/n/node-demo-01/api/account/oidc/login?lang=ja')
            expect(consumeOIDCReturnTarget('/panel/')).toEqual({ href: location.pathname + location.hash })
            expect(oidc.text()).toBe('Single sign-on')
            expect(oidc.attributes('disabled')).toBeDefined()
            expect(oidc.attributes('aria-busy')).toBe('true')
            expect(oidc.find('.fa-spinner').exists()).toBe(true)
            window.dispatchEvent(new Event('pageshow'))
            await wrapper.vm.$nextTick()
            expect(oidc.attributes('disabled')).toBeUndefined()
            expect(oidc.attributes('aria-busy')).toBe('false')
        } finally {
            wrapper.unmount()
            window.sessionStorage.clear()
        }
    })
    it('shows the check after the selected language label', async () => {
        vi.spyOn(Storage.prototype, 'getItem').mockReturnValue('en')
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {})
        const pinia = createPinia()
        const originalLang = document.documentElement.lang
        const wrapper = mount(LocaleSwitch, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } }
        })
        try {
            expect(usePortal().locale).toBe('en')
            await wrapper.get('button').trigger('click')
            const item = wrapper.get('.dropdown-item-active')
            const spans = item.findAll('span')
            expect(spans.map(span => span.text())).toEqual(['🇺🇸', 'English'])
            expect(item.element.lastElementChild?.matches('.fa-check.ml-auto')).toBe(true)
            expect(wrapper.findAll('.dropdown-item .fa-check')).toHaveLength(1)
        } finally {
            wrapper.unmount()
            document.documentElement.lang = originalLang
        }
    })
})
