import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import ContainerPortSelect from '@/component/docker/container-port-select.vue'
import ContainerSelect from '@/component/docker/container-select.vue'
import ImageSelect from '@/component/docker/image-select.vue'
import { expectVueComponents } from '../../support/component'

describe('component/docker', () => {
    it('exports the three shared selectors', () => {
        expectVueComponents([ContainerPortSelect, ContainerSelect, ImageSelect])
    })

    it('passes group color to CSS and preserves option selection and disabled state', async () => {
        const sample = { repoDigests: [], size: 1024, created: 0 }
        const wrapper = mount(ImageSelect, {
            props: {
                modelValue: 'redis:7',
                images: [
                    { ...sample, id: '1', shortId: '1', repoTags: ['redis:7'] },
                    { ...sample, id: '2', shortId: '2', repoTags: ['nginx:1'] },
                    { ...sample, id: '3', shortId: '3', repoTags: ['<none>:<none>'] },
                    { ...sample, id: '4', shortId: '4', repoTags: [] },
                ],
            },
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await wrapper.get('input[role="combobox"]').trigger('focus')
            expect(wrapper.get<HTMLElement>('.select-group').element.style.getPropertyValue('--select-group-color')).toMatch(/^#[0-9a-f]{6}$/i)
            expect(wrapper.get('.select-item-primary[aria-selected="true"]').text()).toContain('redis:7')
            await wrapper.get('input[role="combobox"]').setValue('')
            await wrapper.setProps({ modelValue: '' })
            expect(wrapper.findAll('button.select-item[disabled][aria-selected="false"]')).toHaveLength(2)
            expect(wrapper.find('button.select-item[aria-selected="true"]').exists()).toBe(false)
            await wrapper.get('input[role="combobox"]').setValue('nginx')
            await wrapper.get('button.select-item[aria-selected="false"]').trigger('click')
            const updates = wrapper.emitted('update:modelValue') ?? []
            expect(updates[updates.length - 1]).toEqual(['nginx:1'])
        } finally {
            wrapper.unmount()
        }
    })
})
