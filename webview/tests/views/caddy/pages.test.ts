import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'

import BasicAuth from '@/views/caddy/basic-auth.vue'
import Certs from '@/views/caddy/certs.vue'
import Global from '@/views/caddy/global.vue'
import Raw from '@/views/caddy/raw.vue'
import Routes from '@/views/caddy/routes.vue'
import Servers from '@/views/caddy/servers.vue'
import { expectVueComponents } from '../../support/component'

vi.mock('@/service/api', () => ({
    default: {
        caddyConfigInspect: vi.fn(),
        caddyConfigLoad: vi.fn(),
        caddyCertList: vi.fn().mockResolvedValue({ success: true, payload: [] }),
        caddyServerList: vi.fn().mockResolvedValue({ success: true, payload: [] }),
        caddyRouteSnapshot: vi.fn(),
        caddyRouteMove: vi.fn(),
        caddyBasicAuthList: vi.fn().mockResolvedValue({ success: true, payload: [] })
    }
}))

function mountRaw() {
    const pinia = createPinia()
    const portal = usePortal(pinia)
    portal.initialized = true
    vi.spyOn(portal, 'hasPerm').mockReturnValue(true)
    return mount(Raw, {
        global: {
            plugins: [pinia],
            mocks: { $t: (key: string) => key },
            stubs: {
                CodeEditor: {
                    name: 'CodeEditor',
                    props: ['modelValue', 'height', 'lineWrapping', 'disabled'],
                    template: '<div class="panel-frame"><textarea :value="modelValue" :disabled="disabled" @input="$emit(\'update:modelValue\', $event.target.value)" /></div>'
                }
            }
        }
    })
}

describe('views/caddy', () => {
    it('exports all Caddy pages', () => {
        expectVueComponents([BasicAuth, Certs, Global, Raw, Routes, Servers])
    })

    it('shows the cache warning as a note only when there are no certificates', async () => {
        const list = vi.mocked(api.caddyCertList)
        const message = '扫描证书缓存失败'
        list.mockResolvedValueOnce({ success: true, message, payload: [{ key: 'cached-app', source: 'cached', subject: 'app.example.test' }] })
            .mockResolvedValueOnce({ success: true, message, payload: [] })
            .mockResolvedValueOnce({ success: true, payload: [] })
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(false)
        const wrapper = mount(Certs, {
            global: {
                plugins: [pinia], mocks: { $t: (key: string) => key },
                stubs: { PageSearch: true, CertDetailModal: true, CertEditModal: true },
            },
        })
        try {
            const refresh = wrapper.get('button[title="刷新"]')
            await flushPromises()
            expect(wrapper.find('[role="status"]').exists()).toBe(false)
            expect(wrapper.text()).toContain('app.example.test')
            await refresh.trigger('click')
            await flushPromises()
            const emptyState = wrapper.get('.card-body > .empty-state')
            expect(emptyState.get('.empty-state-title').text()).toBe('暂无证书')
            expect(emptyState.get('.empty-state-description[role="status"]').text()).toBe(message)
            await refresh.trigger('click')
            await flushPromises()
            expect(wrapper.find('[role="status"]').exists()).toBe(false)
            expect(wrapper.get('.card-body > .empty-state .empty-state-description').text()).toBe('点击「新建证书」开始创建')
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('shows busy feedback for the selected move on desktop and mobile', async () => {
        vi.spyOn(api, 'caddyRouteSnapshot').mockResolvedValue({ success: true, payload: { revision: 'rev', routes: [{ index: 0 }, { index: 1 }] } })
        let finish!: (result: Awaited<ReturnType<typeof api.caddyRouteMove>>) => void
        const move = vi.spyOn(api, 'caddyRouteMove').mockReturnValue(new Promise(resolve => { finish = resolve }))
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const wrapper = mount(Routes, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { RouteEditModal: true } },
        })
        try {
            await flushPromises()
            const buttons = wrapper.findAll<HTMLButtonElement>('button[title="下移"]')
            const enabled = buttons.filter(button => !button.element.disabled)
            expect(enabled).toHaveLength(2)
            await enabled[0].trigger('click')
            await enabled[1].trigger('click')
            expect(move).toHaveBeenCalledExactlyOnceWith(0, { index: 1, revision: 'rev' }, 'srv0')
            for (const button of enabled) {
                expect(button.attributes('title')).toBe('下移')
                expect(button.attributes('aria-busy')).toBe('true')
                expect(button.element.disabled).toBe(true)
                expect(button.find('.fa-spinner').exists()).toBe(true)
            }
            expect(enabled[1].text()).toBe('下移')
            finish({ success: true })
            await flushPromises()
            expect(wrapper.find('button[aria-busy="true"]').exists()).toBe(false)
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('uses the shared CSS editor layout without wrapping long JSON lines', async () => {
        const inspect = vi.spyOn(api, 'caddyConfigInspect').mockResolvedValue({ success: true, payload: { apps: {} } })
        const wrapper = mountRaw()
        try {
            await flushPromises()
            expect(inspect).toHaveBeenCalledOnce()
            expect(wrapper.get('.editor-page').classes()).toContain('page')
            const body = wrapper.get('.editor-page > .card-body')
            expect(body.attributes('style')).toBeUndefined()
            expect(body.get('div').classes()).toEqual(expect.arrayContaining(['flex-1', 'min-h-min']))
            expect(body.get('p').classes()).toContain('flex-shrink-0')
            const editor = wrapper.getComponent({ name: 'CodeEditor' })
            expect(editor.props('height')).toBe('100%')
            expect(editor.props('lineWrapping')).toBe(false)
            expect(editor.classes().some(name => name.startsWith('min-h-'))).toBe(false)
            expect(wrapper.vm.raw).toBe(JSON.stringify({ apps: {} }, null, 2))
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('keeps save actions stable and prevents duplicate confirmed submissions', async () => {
        vi.spyOn(api, 'caddyConfigInspect').mockResolvedValue({ success: true, payload: { apps: {} } })
        let finish!: (result: Awaited<ReturnType<typeof api.caddyConfigLoad>>) => void
        const load = vi.spyOn(api, 'caddyConfigLoad').mockReturnValue(new Promise(resolve => { finish = resolve }))
        const wrapper = mountRaw()
        try {
            await flushPromises()
            const confirm = vi.spyOn(wrapper.vm.portal, 'showConfirm').mockImplementation(() => {})
            await wrapper.get('textarea').setValue('{"apps":{"http":{}}}')
            await wrapper.get('.toolbar-desktop button[aria-busy]').trigger('click')
            expect(confirm).toHaveBeenCalledOnce()
            const options = confirm.mock.calls[0][0]
            expect(options.title).toBe('提交完整配置')
            expect(options.onConfirm).toBeTypeOf('function')
            const first = options.onConfirm?.()
            const second = options.onConfirm?.()
            await wrapper.vm.$nextTick()
            expect(load).toHaveBeenCalledExactlyOnceWith({ apps: { http: {} } })
            for (const toolbar of ['.toolbar-desktop', '.toolbar-mobile']) {
                const submit = wrapper.get<HTMLButtonElement>(`${toolbar} button[aria-busy]`)
                expect(submit.attributes('aria-busy')).toBe('true')
                expect(submit.element.disabled).toBe(true)
                expect(submit.find('.fa-spinner').exists()).toBe(true)
                expect(wrapper.get<HTMLButtonElement>(`${toolbar} button:first-child`).element.disabled).toBe(true)
            }
            expect(wrapper.get('.toolbar-desktop button[aria-busy]').text()).toBe('提交配置')
            expect(wrapper.get('.toolbar-mobile button[aria-busy]').attributes('title')).toBe('提交配置')
            expect(wrapper.get<HTMLTextAreaElement>('textarea').element.disabled).toBe(true)
            finish({ success: true })
            await Promise.all([first, second])
            await flushPromises()
            expect(wrapper.vm.saving).toBe(false)
            expect(wrapper.get('.toolbar-desktop button[aria-busy]').attributes('aria-busy')).toBe('false')
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it('preserves JSON validation and confirmation before replacing a dirty draft', async () => {
        const inspect = vi.spyOn(api, 'caddyConfigInspect').mockResolvedValue({ success: true, payload: { apps: {} } })
        const load = vi.spyOn(api, 'caddyConfigLoad').mockResolvedValue({ success: true })
        const wrapper = mountRaw()
        try {
            await flushPromises()
            const confirm = vi.spyOn(wrapper.vm.portal, 'showConfirm').mockImplementation(() => {})
            const notify = vi.spyOn(wrapper.vm.portal, 'showNotification').mockImplementation(() => {})
            await wrapper.get('textarea').setValue('[]')
            await wrapper.get('.toolbar-desktop button[aria-busy]').trigger('click')
            expect(notify).toHaveBeenCalledWith('error', '配置 JSON 必须是对象')
            expect(confirm).not.toHaveBeenCalled()
            expect(load).not.toHaveBeenCalled()
            await wrapper.get('.toolbar-desktop button:first-child').trigger('click')
            expect(confirm).toHaveBeenCalledOnce()
            expect(inspect).toHaveBeenCalledOnce()
            expect(wrapper.vm.raw).toBe('[]')
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
