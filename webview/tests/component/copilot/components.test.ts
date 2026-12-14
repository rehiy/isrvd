import { flushPromises, mount } from '@vue/test-utils'
import { AxiosError, AxiosHeaders } from 'axios'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { executeCopilotAPI, httpError } from '@/helper/copilot/api'

vi.mock('@/helper/copilot/api', async importOriginal => ({
    ...await importOriginal<typeof import('@/helper/copilot/api')>(),
    previewCopilotAPICall: () => ({ method: 'PUT', path: '/fixture', summary: 'Fixture' }),
    executeCopilotAPI: vi.fn()
}))

vi.mock('@copilotkit/vue', () => ({
    CopilotChatConfigurationProvider: { render: () => null },
    CopilotKitProvider: { render: () => null },
    CopilotSidebar: { render: () => null },
    useCopilotAction: () => undefined,
    useCopilotReadable: () => undefined,
    useFrontendTool: () => undefined
}))

import ApiCard from '@/component/copilot/api-card.vue'
import Chat from '@/component/copilot/chat.vue'
import Copilot from '@/component/copilot/index.vue'
import InspectorButton from '@/component/copilot/inspector-button.vue'
import { expectVueComponents } from '../../support/component'

describe('component/copilot', () => {
    it('exports renderable components', () => {
        expectVueComponents([ApiCard, Chat, Copilot, InspectorButton])
    })

    it('keeps the localized API error in the inline Copilot result', () => {
        const headers = new AxiosHeaders()
        const config = { headers }
        const error = new AxiosError('Request failed with status code 503', undefined, config, undefined, {
            status: 503, statusText: 'Service Unavailable', config, headers,
            data: { success: false, message: 'OpenAPI 文档不可用' },
        })
        expect(httpError(error)).toMatchObject({ success: false, message: 'OpenAPI 文档不可用' })
    })

    it('shows progress on the cancel button without changing labels or invoking the mutation', async () => {
        let finish!: () => void
        const promise = new Promise<void>(resolve => {
            finish = resolve
        })
        const respond = vi.fn<() => Promise<void>>().mockReturnValue(promise)
        const wrapper = mount(ApiCard, {
            props: { status: 'executing', approval: true, respond },
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key } }
        })
        try {
            const cancel = wrapper.get('button.btn-secondary')
            const approve = wrapper.get('button.btn-primary')
            await cancel.trigger('click')
            expect(cancel.text()).toBe('取消')
            expect(cancel.attributes('aria-busy')).toBe('true')
            expect(approve.text()).toBe('确认执行')
            expect(approve.attributes('aria-busy')).toBe('false')
            expect(executeCopilotAPI).not.toHaveBeenCalled()
            finish()
            await flushPromises()
            expect(cancel.attributes('disabled')).toBeDefined()
            expect(approve.attributes('disabled')).toBeDefined()
        } finally {
            wrapper.unmount()
        }
    })

    it('runs a confirmed mutation once while the approval card is still visible', async () => {
        const result = { success: true }
        const execute = vi.mocked(executeCopilotAPI).mockResolvedValueOnce(result)
        const respond = vi.fn<(result: unknown) => Promise<void>>().mockResolvedValue(undefined)
        const wrapper = mount(ApiCard, {
            props: { status: 'executing', approval: true, respond },
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key } }
        })
        try {
            const approve = wrapper.get('button.btn-primary')
            await approve.trigger('click')
            await flushPromises()
            await approve.trigger('click')
            await flushPromises()
            expect(execute).toHaveBeenCalledOnce()
            expect(respond).toHaveBeenCalledExactlyOnceWith(result)
        } finally {
            wrapper.unmount()
            execute.mockReset()
        }
    })
})
