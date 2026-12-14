import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import api from '@/service/api'

import ContainerCreateModal from '@/views/docker/widget/container-create-modal.vue'
import ContainerTabs from '@/views/docker/widget/container-tabs.vue'
import ImageBuildModal from '@/views/docker/widget/image-build-modal.vue'
import RegistryPushModal from '@/views/docker/widget/registry-push-modal.vue'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({
    default: { dockerImageList: vi.fn(), dockerNetworkList: vi.fn(), composeDockerDeploy: vi.fn() },
}))

describe('views/docker/widget', () => {
    it('exports docker shared widgets', () => {
        expectVueComponents([ContainerCreateModal, ContainerTabs, ImageBuildModal, RegistryPushModal])
    })

    it('submits a fractional CPU limit through the native confirmation button', async () => {
        vi.spyOn(api, 'dockerImageList').mockResolvedValue({ success: true, payload: [] })
        vi.spyOn(api, 'dockerNetworkList').mockResolvedValue({ success: true, payload: [] })
        const deploy = vi.spyOn(api, 'composeDockerDeploy').mockResolvedValue({ success: true })
        const wrapper = mount(ContainerCreateModal, {
            attachTo: document.body,
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { Teleport: true, ImageSelect: true } },
        })
        try {
            wrapper.vm.show()
            await flushPromises()
            wrapper.getComponent({ name: 'ImageSelect' }).vm.$emit('update:modelValue', 'alpine:3')
            await wrapper.get('input[required]').setValue('example')
            await wrapper.get('button[aria-expanded="false"]').trigger('click')
            const cpu = wrapper.get<HTMLInputElement>('input[placeholder="请输入 CPU 限制（核心数）"]')
            await cpu.setValue('0.25')
            expect(cpu.element.validity.stepMismatch).toBe(false)
            wrapper.get<HTMLButtonElement>('button[form][type="submit"]').element.click()
            expect(deploy).toHaveBeenCalledExactlyOnceWith({ content: expect.stringContaining('cpus: 0.25') })
            await flushPromises()
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
