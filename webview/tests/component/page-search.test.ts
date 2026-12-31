import { mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'

import PageSearch from '@/component/page-search.vue'

let wrapper: VueWrapper

const mountSearch = (props: Record<string, unknown> = {}) => {
    wrapper = mount(PageSearch, {
        props: { searchKey: 'demo', typeToSearch: true, ...props },
        attachTo: document.body,
        global: { mocks: { $t: (key: string) => key } }
    })
}

const isOpen = () => wrapper.classes().includes('page-search-open')

const clickOutside = async () => {
    document.body.click()
    await wrapper.vm.$nextTick()
}

describe('component/page-search', () => {
    afterEach(() => {
        wrapper.unmount()
    })

    it('expands and focuses the input from the button', async () => {
        mountSearch()
        expect(isOpen()).toBe(false)

        await wrapper.get('button').trigger('click')
        expect(document.activeElement).toBe(wrapper.get('input').element)
        expect(isOpen()).toBe(true)
        expect(wrapper.find('button').exists()).toBe(false)
    })

    it('stays open on blur until the click elsewhere completes', async () => {
        mountSearch()
        const input = wrapper.get('input').element
        input.focus()
        await clickOutside()
        expect(isOpen()).toBe(true)

        input.blur()
        await wrapper.vm.$nextTick()
        expect(isOpen()).toBe(true)
        await clickOutside()
        expect(isOpen()).toBe(false)
    })

    it('stays open while it has a keyword', async () => {
        mountSearch({ modelValue: 'nginx' })
        await clickOutside()
        expect(isOpen()).toBe(true)
    })

    it('is always open without type-to-search', () => {
        mountSearch({ typeToSearch: false })
        expect(isOpen()).toBe(true)
        expect(wrapper.find('button').exists()).toBe(false)
    })
})
