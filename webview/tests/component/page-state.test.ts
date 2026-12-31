import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import PageState from '@/component/page-state.vue'

const mountState = (props: Record<string, unknown>, slots = {}) =>
    mount(PageState, { props, slots, global: { mocks: { $t: (key: string) => key } } })

describe('component/page-state', () => {
    it('shows only the spinner while loading', () => {
        const wrapper = mountState({ loading: true, icon: 'fa-box', title: '暂无数据' })
        expect(wrapper.classes()).toContain('card-body')
        expect(wrapper.find('.spinner-lg').exists()).toBe(true)
        expect(wrapper.find('.empty-state-title').exists()).toBe(false)
    })

    it('renders the empty state and lets the slot replace the description', () => {
        const props = { embedded: true, icon: 'fab fa-docker', title: '暂无容器', description: '说明' }
        const wrapper = mountState(props)
        expect(wrapper.classes()).not.toContain('card-body')
        expect(wrapper.get('.empty-state-icon i').classes()).toEqual(expect.arrayContaining(['fab', 'fa-docker']))
        expect(wrapper.get('.empty-state-icon i').classes()).not.toContain('fas')
        expect(wrapper.get('.empty-state-description').text()).toBe('说明')
        expect(wrapper.find('button').exists()).toBe(false)
        expect(mountState(props, { default: '<em>自定义</em>' }).find('.empty-state-description').exists()).toBe(false)
    })

    it('announces failures and retries on demand', async () => {
        const retry = vi.fn()
        const wrapper = mountState({ failed: true, retry })
        expect(wrapper.get('[role="status"] .empty-state-title').text()).toBe('加载失败')
        await wrapper.get('button').trigger('click')
        expect(retry).toHaveBeenCalledWith()
    })
})
