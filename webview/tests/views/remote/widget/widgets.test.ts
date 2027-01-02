import { webcrypto } from 'node:crypto'
import { flushPromises, mount } from '@vue/test-utils'
import { AxiosError, type AxiosAdapter, type AxiosInstance } from 'axios'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'
import { http } from '@/service/client'
import CredentialEditModal from '@/views/remote/widget/credential-edit-modal.vue'
import HostEditModal from '@/views/remote/widget/host-edit-modal.vue'
import SftpPanel from '@/views/remote/widget/sftp-panel.vue'
import { expectVueComponents } from '../../../support/component'

vi.unmock('@/service/api')

describe('views/remote/widget', () => {
    // 共用 Pinia，避免在同一 Axios 客户端重复注册解包拦截器。
    const pinia = createPinia()

    it('uses password fields for desktop edits', async () => {
        const wrapper = mount(HostEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        const { defaults } = http as unknown as AxiosInstance
        const originalAdapter = defaults.adapter
        const credentials = [
            { id: 'ssh', name: 'Linux', user: 'root', description: '' },
            { id: 'rdp', protocol: 'rdp', name: 'Old desktop credential', user: 'demo', description: '' }
        ]
        defaults.adapter = async config => ({
            config, status: 200, statusText: 'OK', headers: {},
            data: { success: true, payload: credentials }
        })
        try {
            wrapper.vm.show({ id: 'desktop', name: 'Desktop', addr: 'desktop.example:3389', user: 'demo', protocol: 'rdp', description: '' })
            await flushPromises()
            expect(wrapper.get<HTMLSelectElement>('select[name="protocol"]').element.value).toBe('rdp')
            expect(wrapper.get<HTMLSelectElement>('select[name="protocol"]').element.disabled).toBe(true)
            expect(wrapper.get<HTMLInputElement>('input[autocomplete="off"]').element.value).toBe('demo')
            credentials[1] = { id: 'rdp-new', protocol: 'rdp', name: 'Windows', user: 'demo', description: '' }
            wrapper.vm.show()
            await flushPromises()
            const protocol = wrapper.get('select[name="protocol"]')
            await wrapper.get('select[name="credentialId"]').setValue('ssh')
            await protocol.setValue('rdp')
            expect(wrapper.get<HTMLSelectElement>('select[name="credentialId"]').element.value).toBe('')
            await flushPromises()
            const select = wrapper.get('select[name="credentialId"]')
            expect(select.text()).toContain('Windows')
            expect(select.text()).not.toContain('Linux')
            expect(select.text()).not.toContain('Old desktop credential')
            expect(wrapper.find('input[type="password"]').exists()).toBe(true)
            expect(wrapper.find('textarea').exists()).toBe(false)
        } finally {
            defaults.adapter = originalAdapter
            wrapper.unmount()
        }
    })


    it('registers a trusted PEM fingerprint locally without sending the certificate', async () => {
        const pem = `-----BEGIN CERTIFICATE-----
MIIBkTCCATegAwIBAgIUT9+nj45xQGIE4oXE6PNil995IKcwCgYIKoZIzj0EAwIw
HjEcMBoGA1UEAwwTcmRwLWZpeHR1cmUuaW52YWxpZDAeFw0yNzAxMDIwMjEzMDVa
Fw0yNzAyMDEwMjEzMDVaMB4xHDAaBgNVBAMME3JkcC1maXh0dXJlLmludmFsaWQw
WTATBgcqhkjOPQIBBggqhkjOPQMBBwNCAAS/Pg4Tf4Hvqt09eSmzdqJ1+lomZYK/
txkv2vXhfdb/hD1ndibzrBDpmcRLynBJVoQAxeTfxt/RXSXgQeCAxQs/o1MwUTAd
BgNVHQ4EFgQU9sZ7wyp7E1dstdzUUOM/HXd+GiEwHwYDVR0jBBgwFoAU9sZ7wyp7
E1dstdzUUOM/HXd+GiEwDwYDVR0TAQH/BAUwAwEB/zAKBggqhkjOPQQDAgNIADBF
AiEApCGKpp0yRsuosSd41kmcINNFDt+sa6jwRqfi1jwgOFYCIBnXotgxyTo78KqG
eM5AnP62MYeUkUzIHD06emD6w9eg
-----END CERTIFICATE-----`
        const fingerprint = 'b878eeb9e2a9634789a73e40d0101bb9f5d5ac0c321968d11adeb50b3be29a31'
        const { defaults } = http as unknown as AxiosInstance
        const originalAdapter = defaults.adapter
        const request = vi.fn<AxiosAdapter>().mockImplementation(async config => ({
            config, status: 200, statusText: 'OK', headers: {},
            data: { success: true, payload: config.method === 'get' ? [] : undefined }
        }))
        defaults.adapter = request
        vi.stubGlobal('crypto', webcrypto)
        const wrapper = mount(HostEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            wrapper.vm.show({ id: 'desktop', name: 'Desktop', addr: 'desktop.example:3389', user: 'demo', protocol: 'rdp', description: '' })
            await flushPromises()
            const input = wrapper.get<HTMLInputElement>('input[name="certFingerprint"]')
            await input.trigger('paste', { clipboardData: { getData: () => pem } })
            await vi.waitFor(() => expect(input.element.value).toBe(fingerprint))
            expect(request).toHaveBeenCalledTimes(1)
            await input.trigger('paste', { clipboardData: { getData: () => pem + '\n' + pem } })
            await flushPromises()
            expect(input.element.value).toBe(fingerprint)
            expect(request).toHaveBeenCalledTimes(1)
            await wrapper.get('form').trigger('submit')
            await flushPromises()
            const update = request.mock.calls[1][0]
            expect(update).toMatchObject({ method: 'put', url: 'remote/host/desktop' })
            expect(JSON.parse(update.data)).toEqual({ name: 'Desktop', addr: 'desktop.example:3389', description: '', protocol: 'rdp', certFingerprint: fingerprint, user: 'demo', password: '', domain: '' })
        } finally {
            defaults.adapter = originalAdapter
            vi.unstubAllGlobals()
            wrapper.unmount()
            const portal = usePortal(pinia)
            for (const { id } of [...portal.notifications]) {
                portal.clearNotification(id)
            }
        }
    })

    it.each([false, true])('keeps the SSH binding on list failure and only shows confirmed usernames (listed: %s)', async (listed) => {
        const { defaults } = http as unknown as AxiosInstance
        const originalAdapter = defaults.adapter
        const replacement = { id: 'other', name: 'Other', description: '', user: 'alternate' }
        const credentials = listed ? [{ id: 'shared', name: 'Shared', description: '', user: 'current' }, replacement] : [replacement]
        const request = vi.fn<AxiosAdapter>()
            .mockRejectedValueOnce(new AxiosError('fixture', 'ERR_NETWORK', undefined, {}))
            .mockImplementation(async config => ({
                config, status: 200, statusText: 'OK', headers: {},
                data: { success: true, payload: config.method === 'get' ? credentials : undefined }
            }))
        defaults.adapter = request
        const wrapper = mount(HostEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        const host = { id: 'node', name: 'Node', addr: 'node.example.test', description: '', user: 'snapshot', credentialId: 'shared', credentialName: 'Shared' }
        try {
            wrapper.vm.show(host)
            await flushPromises()
            const select = () => wrapper.get<HTMLSelectElement>('select[name="credentialId"]')
            const selected = () => select().element.selectedOptions[0]
            expect(wrapper.get('[role="status"]').text()).toBe('加载失败')
            expect(selected().value).toBe('shared')
            expect(selected().textContent?.trim()).toBe('Shared')
            expect(wrapper.find('input[disabled]').exists()).toBe(false)
            expect(wrapper.find('input[autocomplete="off"]').exists()).toBe(false)

            if (listed) {
                await wrapper.get('form').trigger('submit')
                await flushPromises()
                const update = request.mock.calls[1][0]
                expect(update).toMatchObject({ method: 'put', url: 'remote/host/node' })
                expect(JSON.parse(update.data)).toEqual({ name: host.name, addr: host.addr, description: '', credentialId: 'shared' })
                wrapper.vm.show(host)
            } else {
                await wrapper.get('form button[type="button"]').trigger('click')
            }
            await flushPromises()
            expect(request.mock.calls.filter(([config]) => config.method === 'get')).toHaveLength(2)
            expect(wrapper.find('[role="status"]').exists()).toBe(false)
            expect(selected().value).toBe('shared')
            expect(selected().disabled).toBe(!listed)
            if (listed) {
                expect(selected().textContent?.trim()).toBe('Shared (current)')
                expect(wrapper.get<HTMLInputElement>('input[disabled]').element.value).toBe('current')
            } else {
                expect(wrapper.find('input[disabled]').exists()).toBe(false)
            }
            await select().setValue('other')
            expect(wrapper.get<HTMLInputElement>('input[disabled]').element.value).toBe('alternate')
            expect(wrapper.find('option[value="shared"]').exists()).toBe(listed)
            await select().setValue('')
            expect(wrapper.get<HTMLInputElement>('input[autocomplete="off"]').element.value).toBe('')
        } finally {
            wrapper.unmount()
            defaults.adapter = originalAdapter
            const portal = usePortal(pinia)
            for (const { id } of [...portal.notifications]) {
                portal.clearNotification(id)
            }
        }
    })

    it.each([false, true])('keeps cached SSH options usable after a failed refresh (empty retry: %s)', async empty => {
        const { defaults } = http as unknown as AxiosInstance
        const originalAdapter = defaults.adapter
        const credential = { id: 'new', name: 'New credential', description: '', user: 'current' }
        let credentials = [{ id: 'other', name: 'Other', description: '', user: 'alternate' }]
        const request = vi.fn<AxiosAdapter>().mockImplementation(async config => ({
            config, status: 200, statusText: 'OK', headers: {}, data: { success: true, payload: credentials }
        }))
        defaults.adapter = request
        const wrapper = mount(HostEditModal, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            wrapper.vm.show()
            await flushPromises()
            expect(wrapper.get('option[value="other"]').text()).toBe('Other (alternate)')
            await wrapper.get('button[aria-label="关闭"]').trigger('click')

            credentials = empty ? [] : [...credentials, credential]
            request.mockRejectedValueOnce(new AxiosError('fixture', 'ERR_NETWORK', undefined, {}))
            wrapper.vm.show({ id: 'node', name: 'Node', addr: 'node.example.test', description: '', user: 'snapshot', credentialId: credential.id, credentialName: 'Saved name' })
            await flushPromises()
            expect(request).toHaveBeenCalledTimes(2)
            expect(wrapper.get('[role="status"]').text()).toBe('加载失败')
            const select = () => wrapper.get<HTMLSelectElement>('select[name="credentialId"]')
            const selected = () => select().element.selectedOptions[0]
            expect(selected()).toMatchObject({ value: credential.id, disabled: true })
            expect(selected().textContent?.trim()).toBe('Saved name')
            expect(select().element.disabled).toBe(false)
            expect(wrapper.get<HTMLOptionElement>('option[value="other"]').element.disabled).toBe(false)
            if (empty) {
                await select().setValue('other')
                expect(wrapper.get<HTMLInputElement>('input[disabled]').element.value).toBe('alternate')
                await select().setValue('')
            }

            await wrapper.get('form button[type="button"]').trigger('click')
            await flushPromises()
            expect(request).toHaveBeenCalledTimes(3)
            expect(wrapper.find('[role="status"]').exists()).toBe(false)
            expect(wrapper.find('option[value="other"]').exists()).toBe(!empty)
            if (empty) {
                expect(selected().value).toBe('')
            } else {
                expect(selected()).toMatchObject({ value: credential.id, disabled: false })
                expect(selected().textContent?.trim()).toBe('New credential (current)')
                expect(wrapper.get<HTMLInputElement>('input[disabled]').element.value).toBe('current')
            }
        } finally {
            wrapper.unmount()
            defaults.adapter = originalAdapter
            const portal = usePortal(pinia)
            for (const { id } of [...portal.notifications]) {
                portal.clearNotification(id)
            }
        }
    })

    it('exports remote forms and the SFTP panel', () => {
        expectVueComponents([CredentialEditModal, HostEditModal, SftpPanel])
    })
})
