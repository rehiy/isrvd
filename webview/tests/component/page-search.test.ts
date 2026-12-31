import { mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import PageSearch from '@/component/page-search.vue'

let wrapper: VueWrapper

const mountSearch = (props: Record<string, unknown> = {}) => {
    wrapper = mount(PageSearch, {
        props: { searchKey: 'demo', typeToSearch: true, ...props },
        attachTo: document.body,
        global: { mocks: { $t: (key: string) => key } }
    })
    return wrapper
}

const isCollapsed = () => wrapper.classes().includes('page-search-collapsed')

const settle = async () => {
    vi.runAllTimers()
    await wrapper.vm.$nextTick()
}

describe('component/page-search', () => {
    beforeEach(() => {
        vi.useFakeTimers()
    })

    afterEach(() => {
        wrapper.unmount()
        vi.useRealTimers()
    })

    it('expands and focuses the input from the toggle button', async () => {
        mountSearch()
        expect(isCollapsed()).toBe(true)

        await wrapper.get('button').trigger('click')
        await settle()
        expect(document.activeElement).toBe(wrapper.get('input').element)
        expect(isCollapsed()).toBe(false)
        expect(wrapper.find('button').exists()).toBe(false)
    })

    it('collapses after losing focus only while empty', async () => {
        mountSearch()
        const input = wrapper.get('input').element
        input.focus()
        input.blur()
        await settle()
        expect(isCollapsed()).toBe(true)

        await wrapper.setProps({ modelValue: 'nginx' })
        expect(isCollapsed()).toBe(false)
        input.focus()
        input.blur()
        await settle()
        expect(isCollapsed()).toBe(false)
    })

    it('keeps the layout until a press on another control is released', async () => {
        mountSearch()
        const input = wrapper.get('input').element
        input.focus()
        window.dispatchEvent(new Event('pointerdown'))
        input.blur()
        await settle()
        expect(isCollapsed()).toBe(false)

        window.dispatchEvent(new Event('pointerup'))
        await wrapper.vm.$nextTick()
        expect(isCollapsed()).toBe(false)
        await settle()
        expect(isCollapsed()).toBe(true)
    })

    it('never collapses without type-to-search', () => {
        mountSearch({ typeToSearch: false })
        expect(isCollapsed()).toBe(false)
        expect(wrapper.find('button').exists()).toBe(false)
    })
})
