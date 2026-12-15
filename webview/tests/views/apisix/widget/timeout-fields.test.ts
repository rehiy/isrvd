import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import TimeoutFields from '@/views/apisix/widget/timeout-fields.vue'

const mountFields = (props: Record<string, unknown> = {}) =>
    mount(TimeoutFields, {
        props: { connect: '', send: '', read: '', ...props },
        global: { mocks: { $t: (key: string) => key } }
    })

describe('TimeoutFields', () => {
    it('渲染三个数值输入并回显传入值', () => {
        const wrapper = mountFields({ connect: 1, send: 2, read: 3 })
        const inputs = wrapper.findAll('input')
        expect(inputs).toHaveLength(3)
        expect(inputs.every(input => input.attributes('type') === 'number')).toBe(true)
        expect(inputs.map(input => (input.element as HTMLInputElement).value)).toEqual(['1', '2', '3'])
    })

    it.each([
        [0, 'update:connect'],
        [1, 'update:send'],
        [2, 'update:read']
    ])('第 %i 个输入以数字提交', async (index, event) => {
        const wrapper = mountFields()
        await wrapper.findAll('input')[index].setValue('7')
        expect(wrapper.emitted(event)).toEqual([[7]])
    })

    it('清空输入时提交空串而非 NaN', async () => {
        const wrapper = mountFields({ connect: 5 })
        await wrapper.findAll('input')[0].setValue('')
        expect(wrapper.emitted('update:connect')).toEqual([['']])
    })
})
