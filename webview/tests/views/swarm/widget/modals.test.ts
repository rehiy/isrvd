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

    it('trims the service name and only submits once while keeping the confirm label stable', async () => {
        type Result = Awaited<ReturnType<typeof api.swarmServiceCreate>>
        let resolve!: (result: Result) => void
        const promise = new Promise<Result>(done => {
            resolve = done
        })
        const create = vi.mocked(api.swarmServiceCreate).mockReset().mockReturnValueOnce(promise)
        const wrapper = mount(ServiceCreateModal, {
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true, ImageSelect: true } }
        })
        try {
            wrapper.vm.show()
            await flushPromises()
            const name = wrapper.get<HTMLInputElement>('input[placeholder="请输入服务名"]')
            const confirm = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            await name.setValue('   ')
            expect(confirm.element.disabled).toBe(true)
            await wrapper.get('form').trigger('submit')
            expect(create).not.toHaveBeenCalled()

            name.element.value = '  demo  '
            name.element.dispatchEvent(new Event('input', { bubbles: true }))
            await flushPromises()
            const submit = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            const idleLabel = submit.text()
            expect(idleLabel).toBe('新建')
            expect(submit.element.disabled).toBe(false)
            await submit.trigger('click')
            expect(create).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ name: 'demo' }))
            const busy = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            expect(busy.element.disabled).toBe(true)
            expect(busy.attributes('aria-busy')).toBe('true')
            expect(busy.find('.fa-spinner').exists()).toBe(true)
            expect(busy.text()).toBe(idleLabel)
            await wrapper.get('form').trigger('submit')
            expect(create).toHaveBeenCalledOnce()

            resolve({ success: true })
            await flushPromises()
            expect(wrapper.emitted('success')).toHaveLength(1)
            expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })
})
