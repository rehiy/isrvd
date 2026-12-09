import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { loginWithPasskey, PasskeyLocalError } from '@/helper/webauthn'

import LocaleSwitch from '@/component/locale-switch.vue'

vi.mock('@/service/api', () => ({
    default: {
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
            expect(item.element.firstElementChild?.textContent).toBe('English')
            expect(item.element.lastElementChild?.matches('.fa-check.ml-auto')).toBe(true)
            expect(wrapper.findAll('.dropdown-item .fa-check')).toHaveLength(1)
        } finally {
            wrapper.unmount()
            document.documentElement.lang = originalLang
        }
    })
})
