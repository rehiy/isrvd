import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import QRCode from 'qrcode'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import * as dom from '@/helper/dom'
import { consumeOIDCReturnTarget } from '@/helper/oidc'
import { loginWithPasskey, PasskeyLocalError } from '@/helper/webauthn'

import LocaleSwitch from '@/component/locale-switch.vue'
import AccountTokens from '@/views/account/apikey.vue'
import LoginRunner from '@/views/account/login-runner.vue'
import Login from '@/views/account/login.vue'
import AccountPasskeys from '@/views/account/passkeys.vue'
import AccountPassword from '@/views/account/password.vue'

import { loadLocale, translate } from '@/locales'

vi.mock('@/service/api', () => ({
    default: {
        accountLogin: vi.fn(),
        accountPasskeyLoginBegin: vi.fn(),
        accountPasskeyLoginFinish: vi.fn(),
        accountPasskeyCredentialList: vi.fn(),
        accountPasskeyCredentialNameUpdate: vi.fn(),
        accountPasswordChange: vi.fn(),
        accountTwoFactorStatus: vi.fn(),
        accountTOTPBegin: vi.fn(),
        accountTOTPEnable: vi.fn(),
        accountTOTPDisable: vi.fn(),
        accountTokenCreate: vi.fn()
    }
}))

afterEach(() => vi.unstubAllGlobals())

describe('views/account', () => {
    it('submits the password form from the toolbar without submitting the TOTP controls', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        portal.permissions = ['GET /api/account/2fa/status', 'POST /api/account/2fa/totp/disable']
        vi.mocked(api.accountTwoFactorStatus).mockResolvedValue({ success: true, payload: { enabled: true } })
        vi.mocked(api.accountPasswordChange).mockResolvedValueOnce({ success: true })
        const wrapper = mount(AccountPassword, {
            attachTo: document.body,
            global: { plugins: [pinia], mocks: { $t: (key: string) => key } }
        })
        try {
            await flushPromises()
            const save = wrapper.get<HTMLButtonElement>('button[form="account-password-form"]').element
            const [oldPassword, newPassword, confirmPassword] = wrapper.findAll('input[type="password"]')
            expect(save.disabled).toBe(true)
            expect(wrapper.get('label[for="account-totp-disable-code"]').text()).toBe('输入当前验证码以禁用')
            await wrapper.get('#account-totp-disable-code').setValue('123456')
            await oldPassword.setValue('old-fixture')
            await newPassword.setValue('new-fixture')
            expect(save.disabled).toBe(true)
            await confirmPassword.setValue('new-fixture')
            expect(save.disabled).toBe(false)
            save.click()
            await flushPromises()
            expect(api.accountPasswordChange).toHaveBeenCalledExactlyOnceWith({ oldPassword: 'old-fixture', newPassword: 'new-fixture' })
            expect(api.accountTOTPDisable).not.toHaveBeenCalled()
            expect(save.disabled).toBe(true)
        } finally {
            wrapper.unmount()
        }
    })
    it('retries TOTP loading and falls back to the manual secret when QR generation fails', async () => {
        const pinia = createPinia()
        usePortal(pinia).permissions = ['GET /api/account/2fa/status', 'POST /api/account/2fa/totp/begin', 'POST /api/account/2fa/totp/enable']
        const statusError = new Error('status failed')
        const setupError = new Error('setup failed')
        const status = vi.mocked(api.accountTwoFactorStatus).mockReset().mockRejectedValueOnce(statusError)
            .mockResolvedValue({ success: true, payload: { enabled: false } })
        const begin = vi.mocked(api.accountTOTPBegin).mockReset().mockRejectedValueOnce(setupError)
            .mockResolvedValueOnce({ success: true, payload: { secret: 'test-secret', uri: 'otpauth://totp/test' } })
        vi.spyOn(QRCode, 'toDataURL').mockRejectedValueOnce(new Error('QR code failed'))
        const errorHandler = vi.fn()
        const wrapper = mount(AccountPassword, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, config: { errorHandler } }
        })
        try {
            const section = wrapper.get('section')
            const retry = () => section.get('button.btn-sm').trigger('click')
            await flushPromises()
            expect(section.text()).not.toContain('未启用')
            expect(begin).not.toHaveBeenCalled()
            await retry()
            await flushPromises()
            expect(section.find('#account-totp-secret').exists()).toBe(false)
            await retry()
            await flushPromises()
            expect(errorHandler.mock.calls.map(call => call[0])).toEqual([statusError, setupError])
            expect(status).toHaveBeenCalledTimes(3)
            expect(begin).toHaveBeenCalledTimes(2)
            expect(status.mock.invocationCallOrder[2]).toBeLessThan(begin.mock.invocationCallOrder[1])
            expect(section.find('img').exists()).toBe(false)
            expect(section.get<HTMLInputElement>('#account-totp-secret').element.value).toBe('test-secret')
        } finally {
            wrapper.unmount()
        }
    })

    it('shows the enabled TOTP state without starting setup again when another tab enabled it', async () => {
        const pinia = createPinia()
        usePortal(pinia).permissions = ['GET /api/account/2fa/status', 'POST /api/account/2fa/totp/begin', 'POST /api/account/2fa/totp/enable', 'POST /api/account/2fa/totp/disable']
        const status = vi.mocked(api.accountTwoFactorStatus).mockReset()
            .mockResolvedValueOnce({ success: true, payload: { enabled: false } })
            .mockResolvedValueOnce({ success: true, payload: { enabled: true } })
        const failure = new Error('setup failed')
        const begin = vi.mocked(api.accountTOTPBegin).mockReset().mockRejectedValueOnce(failure)
        const errorHandler = vi.fn()
        const wrapper = mount(AccountPassword, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, config: { errorHandler } }
        })
        try {
            await flushPromises()
            const section = wrapper.get('section')
            expect(errorHandler).toHaveBeenCalledWith(failure, expect.anything(), expect.anything())
            await section.get('button.btn-sm').trigger('click')
            await flushPromises()
            expect(status).toHaveBeenCalledTimes(2)
            expect(begin).toHaveBeenCalledTimes(1)
            expect(section.get('.badge-success').text()).toBe('已启用')
            expect(section.find('#account-totp-disable-code').exists()).toBe(true)
            expect(section.find('button.btn-sm').exists()).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })

    it('does not reread TOTP status after successful setup, enable or disable', async () => {
        const pinia = createPinia()
        usePortal(pinia).permissions = ['GET /api/account/2fa/status', 'POST /api/account/2fa/totp/begin', 'POST /api/account/2fa/totp/enable', 'POST /api/account/2fa/totp/disable']
        const status = vi.mocked(api.accountTwoFactorStatus).mockReset().mockResolvedValue({ success: true, payload: { enabled: false } })
        const begin = vi.mocked(api.accountTOTPBegin).mockReset().mockResolvedValue({ success: true, payload: { secret: 'fixture-secret', uri: '' } })
        const enable = vi.mocked(api.accountTOTPEnable).mockReset().mockResolvedValueOnce({ success: true })
        const disable = vi.mocked(api.accountTOTPDisable).mockReset().mockResolvedValueOnce({ success: true })
        const wrapper = mount(AccountPassword, { global: { plugins: [pinia], mocks: { $t: (key: string) => key } } })
        try {
            await flushPromises()
            const section = wrapper.get('section')
            await section.get('#account-totp-enable-code').setValue('123456')
            await section.get('button.btn-emerald').trigger('click')
            await flushPromises()
            expect(enable).toHaveBeenCalledExactlyOnceWith({ secret: 'fixture-secret', code: '123456' })
            await section.get('#account-totp-disable-code').setValue('987654')
            await section.get('button.btn-amber').trigger('click')
            await flushPromises()
            expect(disable).toHaveBeenCalledExactlyOnceWith({ code: '987654' })
            expect(status).toHaveBeenCalledTimes(1)
            expect(begin).toHaveBeenCalledTimes(2)
            expect(section.find('#account-totp-secret').exists()).toBe(true)
        } finally {
            wrapper.unmount()
        }
    })

    it('keeps token generation permission-gated and supports copying and dismissing the result', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.mocked(api.accountTokenCreate).mockResolvedValueOnce({ success: true, payload: { name: 'automation', token: 'fixture-token' } })
        const copy = vi.spyOn(dom, 'copyToClipboard').mockResolvedValue(true)
        const wrapper = mount(AccountTokens, {
            attachTo: document.body,
            global: { plugins: [pinia], mocks: { $t: (key: string) => key } }
        })
        try {
            expect(wrapper.find('#apikey-form').exists()).toBe(false)
            expect(wrapper.find('.page-toolbar button').exists()).toBe(false)
            expect(wrapper.text()).toContain('无权限创建 API 令牌')
            portal.permissions = ['POST /api/account/token']
            await wrapper.vm.$nextTick()
            expect(wrapper.findAll('h2').map(title => title.text())).toEqual(['生成令牌', '调用方式'])
            const tokenSection = wrapper.get('section:has(#apikey-form)')
            expect(tokenSection.text()).toContain('创建后仅显示一次，请立即复制保存')
            const generate = () => wrapper.get<HTMLButtonElement>('button[form="apikey-form"]').element
            expect(generate().disabled).toBe(true)
            await wrapper.get('#apikey-form input').setValue(' automation ')
            await wrapper.get('#apikey-form select').setValue('3600')
            generate().click()
            await flushPromises()
            expect(api.accountTokenCreate).toHaveBeenCalledExactlyOnceWith({ name: 'automation', expiresIn: 3600 })
            expect(tokenSection.get('code').text()).toBe('fixture-token')
            const example = wrapper.get('pre code').text()
            expect(example).toMatch(/^curl \\\n/)
            expect(example).toContain('Authorization: Bearer YOUR_API_TOKEN')
            expect(example).toContain('/api/overview/version?current=1')
            expect(example).not.toContain('fixture-token')
            await wrapper.get('.page-toolbar button[type="button"]').trigger('click')
            expect(copy).toHaveBeenCalledExactlyOnceWith('fixture-token')
            await tokenSection.get('button[aria-label="关闭"]').trigger('click')
            expect(tokenSection.find('code').exists()).toBe(false)
            expect(generate().disabled).toBe(true)
        } finally {
            wrapper.unmount()
            copy.mockRestore()
        }
    })
    it('keeps the Passkey rename draft after a failed request and allows retrying', async () => {
        const pinia = createPinia()
        usePortal(pinia).permissions = ['GET /api/account/passkey/credentials', 'PUT /api/account/passkey/credential/:id']
        vi.mocked(api.accountPasskeyCredentialList).mockResolvedValueOnce({ success: true, payload: [{
            idBase64: 'fixture-id', aaguidBase64: '', signCount: 0, displayName: 'Old name', addedAt: '2026-01-01T00:00:00Z'
        }] })
        const failure = new Error('request failed')
        const rename = vi.mocked(api.accountPasskeyCredentialNameUpdate).mockRejectedValueOnce(failure).mockResolvedValueOnce({ success: true })
        const errorHandler = vi.fn()
        const wrapper = mount(AccountPasskeys, {
            attachTo: document.body,
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, config: { errorHandler } }
        })
        try {
            await flushPromises()
            await wrapper.get('button[aria-label="重命名"]').trigger('click')
            await flushPromises()
            const body = new DOMWrapper(document.body)
            const dialog = body.get('[role="dialog"]')
            const input = dialog.get<HTMLInputElement>('input')
            const confirm = dialog.get<HTMLButtonElement>('button[type="submit"]').element
            await input.setValue(' New name ')
            confirm.click()
            await flushPromises()
            expect(errorHandler).toHaveBeenCalledWith(failure, expect.anything(), expect.any(String))
            expect(body.get('[role="dialog"] input').element).toBe(input.element)
            expect(input.element.value).toBe(' New name ')
            expect(confirm.disabled).toBe(false)
            confirm.click()
            await flushPromises()
            expect(rename.mock.calls).toEqual([['fixture-id', 'New name'], ['fixture-id', 'New name']])
            expect(body.find('[role="dialog"]').exists()).toBe(false)
            expect(wrapper.text()).toContain('New name')
        } finally {
            wrapper.unmount()
        }
    })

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
        const login = vi.mocked(api.accountLogin).mockReset()
        login.mockResolvedValueOnce({ success: true, payload: { username: 'admin', token: 'fixture' } })
        const wrapper = mount(Login, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key, $router: { push } } }
        })
        try {
            await wrapper.get('#username').setValue('admin')
            const input = wrapper.get<HTMLInputElement>('#password')
            const toggle = wrapper.get<HTMLButtonElement>('button[aria-label="显示密码"]')
            await input.setValue(password)
            expect(input.element.type).toBe('password')
            expect(toggle.element.type).toBe('button')
            await toggle.trigger('click')
            expect(input.element.type).toBe('text')
            await toggle.trigger('click')
            expect(input.element.type).toBe('password')
            await toggle.trigger('click')
            await wrapper.get('form').trigger('submit')
            expect(input.element.type).toBe('password')
            expect(login).toHaveBeenCalledExactlyOnceWith({ username: 'admin', password, totpCode: undefined })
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
    it('focuses the TOTP field, submits valid-length codes once and resets when the password changes', async () => {
        const pinia = createPinia()
        usePortal(pinia).passwordDisabled = false
        const login = vi.mocked(api.accountLogin).mockReset()
        const challenge = { success: true, payload: { username: 'alice', twoFactorRequired: true } }
        const errorHandler = vi.fn()
        let rejectAttempt!: (error: Error) => void
        const attempt = new Promise<never>((_, reject) => {
            rejectAttempt = reject
        })
        login.mockResolvedValueOnce(challenge).mockReturnValueOnce(attempt)
            .mockResolvedValueOnce({ success: false }).mockResolvedValueOnce(challenge)
        const wrapper = mount(Login, {
            attachTo: document.body,
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, config: { errorHandler } }
        })
        try {
            await wrapper.get('#username').setValue('alice')
            const password = wrapper.get<HTMLInputElement>('#password')
            await password.setValue('fixture')
            password.element.focus()
            await wrapper.get('form').trigger('submit')
            await flushPromises()
            const code = wrapper.get('#totp-code')
            const submit = wrapper.get<HTMLButtonElement>('button[type="submit"]')
            expect(document.activeElement).toBe(code.element)
            expect(submit.element.disabled).toBe(true)
            await code.setValue('01234')
            expect(submit.element.disabled).toBe(false)
            await code.setValue('01234x')
            expect(login).toHaveBeenCalledTimes(1)

            await code.setValue('012345')
            expect(login).toHaveBeenNthCalledWith(2, { username: 'alice', password: 'fixture', totpCode: '012345' })
            await wrapper.get('form').trigger('submit')
            expect(login).toHaveBeenCalledTimes(2)
            rejectAttempt(new Error('Invalid TOTP code'))
            await flushPromises()
            expect(errorHandler).toHaveBeenCalledOnce()
            expect(login).toHaveBeenCalledTimes(2)
            await code.setValue('012346')
            expect(login).toHaveBeenNthCalledWith(3, { username: 'alice', password: 'fixture', totpCode: '012346' })

            await password.setValue('changed')
            expect(wrapper.find('#totp-code').exists()).toBe(false)
            await wrapper.get('form').trigger('submit')
            await flushPromises()
            expect(login).toHaveBeenLastCalledWith({ username: 'alice', password: 'changed', totpCode: undefined })
            expect(wrapper.get<HTMLInputElement>('#totp-code').element.value).toBe('')
        } finally {
            wrapper.unmount()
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
    it('renders rapid-assembly slots, colorful logo, and autofill attributes', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        portal.passwordDisabled = false
        portal.passkeyEnabled = true
        const wrapper = mount(Login, {
            attachTo: document.body,
            global: { plugins: [pinia], mocks: { $t: (key: string) => key } }
        })
        try {
            expect(wrapper.find('.login-toolbar button[title="切换主题"]').exists()).toBe(true)
            expect(wrapper.find('.login-toolbar button[title^="切换语言"]').exists()).toBe(true)
            expect(wrapper.find('.login-logo[aria-label="iSrvd"] svg').exists()).toBe(true)
            expect(wrapper.findAll('.login-logo path[pathLength="100"]')).toHaveLength(8)
            expect(wrapper.findAll('.login-slot').length).toBeGreaterThanOrEqual(6)

            const username = wrapper.get('#username')
            const password = wrapper.get('#password')
            expect(username.attributes('autocomplete')).toBe('username')
            expect(password.attributes('autocomplete')).toBe('current-password')

        } finally {
            wrapper.unmount()
        }
    })
    it('opens the runner from blank-page Space and keeps keyboard focus inside the dialog until Escape', async () => {
        const pinia = createPinia()
        usePortal(pinia).passwordDisabled = false
        const wrapper = mount(Login, {
            attachTo: document.body,
            global: { plugins: [pinia], mocks: { $t: (key: string) => key } }
        })
        const keydown = (key: string, extra: KeyboardEventInit = {}) => {
            const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...extra })
            document.activeElement?.dispatchEvent(event)
            return event.defaultPrevented
        }
        try {
            await vi.dynamicImportSettled()
            await flushPromises()
            const username = wrapper.get<HTMLInputElement>('#username').element
            username.focus()
            expect(keydown(' ')).toBe(false)
            username.blur()
            expect(keydown(' ', { ctrlKey: true })).toBe(false)
            expect(keydown(' ')).toBe(true)
            await flushPromises()

            const dialog = document.querySelector<HTMLElement>('[role="dialog"][aria-label="iSrvd 跑酷"]')
            expect(dialog).toBeTruthy()
            expect(document.documentElement.classList.contains('modal-open')).toBe(true)
            expect(document.activeElement).toBe(dialog?.querySelector('[role="group"]'))
            expect(keydown('w', { metaKey: true })).toBe(false)
            expect(keydown(' ')).toBe(true)
            username.focus()
            expect(dialog?.contains(document.activeElement)).toBe(true)

            expect(keydown('Escape')).toBe(true)
            await flushPromises()
            expect(document.querySelector('[role="dialog"]')).toBeNull()
            expect(document.documentElement.classList.contains('modal-open')).toBe(false)
            username.focus()
            expect(document.activeElement).toBe(username)
        } finally {
            wrapper.unmount()
        }
    })
    it.each([
        ['zh-Hans', 'iSrvd 跑酷', '速度 1.0×', '得分 00000', '最高分 00042', '空格键', '跳跃', '游戏结束', '再玩一次'],
        ['zh-Hant', 'iSrvd 跑酷', '速度 1.0×', '得分 00000', '最高分 00042', '空白鍵', '跳躍', '遊戲結束', '再玩一次'],
        ['en', 'iSrvd RUN', 'Speed 1.0×', 'Score 00000', 'Best 00042', 'Space', 'Jump', 'Game over', 'Play again'],
        ['ja', 'iSrvd ラン', '速度 1.0倍', 'スコア 00000', 'ハイスコア 00042', 'スペース', 'ジャンプ', 'ゲームオーバー', 'もう一度プレイ']
    ])('localizes runner controls, scores and replay in %s', async (locale, title, speed, score, best, space, jump, over, replay) => {
        await loadLocale(locale)
        vi.spyOn(Storage.prototype, 'getItem').mockReturnValue('42')
        vi.stubGlobal('requestAnimationFrame', () => 0)
        const wrapper = mount(LoginRunner, {
            attachTo: document.body,
            global: { mocks: { $t: (key: string, ...args: unknown[]) => translate(key, locale, ...args) } }
        })
        try {
            await (wrapper.vm as unknown as { open(): Promise<void> }).open()
            await flushPromises()
            const dialog = document.querySelector('[role="dialog"]')
            expect(dialog?.getAttribute('aria-label')).toBe(title)
            for (const label of [speed, score, best, space, jump]) {
                expect(dialog?.textContent).toContain(label)
            }
            await wrapper.setData({ gameOver: true })
            expect(dialog?.querySelector('[role="status"]')?.textContent).toBe(over)
            expect(dialog?.querySelector('button.btn-primary')?.textContent?.trim()).toBe(replay)
        } finally {
            wrapper.unmount()
        }
    })
})
