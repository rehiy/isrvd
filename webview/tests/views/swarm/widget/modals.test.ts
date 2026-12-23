import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import api from '@/service/api'

import NodeLabelModal from '@/views/swarm/widget/node-label-modal.vue'
import ServiceCreateModal from '@/views/swarm/widget/service-create-modal.vue'
import ServiceEditModal from '@/views/swarm/widget/service-edit-modal.vue'
import ServiceScaleModal from '@/views/swarm/widget/service-scale-modal.vue'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({
    default: {
        dockerImageList: vi.fn().mockResolvedValue({ payload: [] }),
        dockerNetworkList: vi.fn().mockResolvedValue({ payload: [] }),
        swarmNodeList: vi.fn().mockResolvedValue({ payload: [] }),
        swarmServiceCreate: vi.fn()
    }
}))

describe('views/swarm/widget', () => {
    it('exports service and node modals', () => {
        expectVueComponents([NodeLabelModal, ServiceCreateModal, ServiceEditModal, ServiceScaleModal])
    })

    it.each(['click', 'requestSubmit'] as const)('validates and submits the service once via native %s', async (action) => {
        type Result = Awaited<ReturnType<typeof api.swarmServiceCreate>>
        let resolve!: (result: Result) => void
        const promise = new Promise<Result>(done => {
            resolve = done
        })
        const create = vi.mocked(api.swarmServiceCreate).mockReset().mockReturnValueOnce(promise)
        const wrapper = mount(ServiceCreateModal, {
            attachTo: document.body,
            global: { mocks: { $t: (key: string) => key }, stubs: { ImageSelect: true } }
        })
        try {
            wrapper.vm.show()
            await flushPromises()
            const getElement = <T extends Element>(root: ParentNode, selector: string): T => {
                const element = root.querySelector<T>(selector)
                if (!element) {
                    throw new Error(`Missing element: ${selector}`)
                }
                return element
            }
            const dialog = getElement(document.body, '[role="dialog"]')
            const getConfirm = () => {
                return getElement<HTMLButtonElement>(dialog, 'button.btn-emerald')
            }
            const getForm = () => {
                return getElement<HTMLFormElement>(dialog, 'form')
            }
            const submit = () => {
                if (action === 'click') {
                    getConfirm().click()
                } else {
                    getForm().requestSubmit()
                }
            }
            const setInput = async (selector: string, value: string) => {
                const input = getElement<HTMLInputElement>(dialog, selector)
                input.value = value
                input.dispatchEvent(new Event('input', { bubbles: true }))
                await flushPromises()
            }
            const name = 'input[placeholder="请输入服务名"]'
            const replicas = 'input[type="number"][min="1"]'
            expect(getConfirm().type).toBe('submit')
            expect(getConfirm().form).toBe(getForm())
            await setInput(name, '   ')
            expect(getConfirm().disabled).toBe(true)
            getForm().requestSubmit()
            expect(create).not.toHaveBeenCalled()

            await setInput(name, '  demo  ')
            const idleLabel = getConfirm().textContent?.trim()
            expect(idleLabel).toBe('新建')
            expect(getConfirm().disabled).toBe(false)
            const advanced = getElement<HTMLButtonElement>(dialog, 'button[aria-expanded]')
            expect(advanced.getAttribute('aria-expanded')).toBe('false')
            expect(dialog.querySelector(replicas)).toBeNull()
            advanced.click()
            await flushPromises()
            expect(advanced.getAttribute('aria-expanded')).toBe('true')
            advanced.click()
            await flushPromises()
            expect(advanced.getAttribute('aria-expanded')).toBe('false')
            expect(dialog.querySelector(replicas)).toBeNull()
            expect(create).not.toHaveBeenCalled()
            advanced.click()
            await flushPromises()
            await setInput(replicas, '0')
            expect(getForm().checkValidity()).toBe(false)
            submit()
            expect(create).not.toHaveBeenCalled()

            await setInput(replicas, '1')
            submit()
            expect(create).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ name: 'demo', replicas: 1 }))
            getForm().requestSubmit()
            expect(create).toHaveBeenCalledOnce()
            await flushPromises()
            const busy = getConfirm()
            expect(busy.disabled).toBe(true)
            expect(busy.getAttribute('aria-busy')).toBe('true')
            expect(busy.querySelector('.fa-spinner')).not.toBeNull()
            expect(busy.textContent?.trim()).toBe(idleLabel)
            getForm().requestSubmit()
            expect(create).toHaveBeenCalledOnce()

            resolve({ success: true })
            await flushPromises()
            expect(wrapper.emitted('success')).toHaveLength(1)
            expect(document.body.contains(dialog)).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })
})
