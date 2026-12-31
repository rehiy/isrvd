import { mount, RouterLinkStub } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import DetailToolbar from '@/component/detail-toolbar.vue'
import ResourceTabs from '@/component/resource-tabs.vue'

const $t = (key: string) => key

describe('component/detail-toolbar', () => {
    beforeEach(() => setActivePinia(createPinia()))

    it('refreshes from both layouts and blocks repeated clicks while loading', async () => {
        const refresh = vi.fn()
        const wrapper = mount(DetailToolbar, {
            props: { icon: 'fa-cube', iconClass: 'bg-blue-500', title: 'web', subtitle: 'id', refresh },
            slots: { actions: '<template #actions="{ mobile }"><i class="slot">{{ mobile }}</i></template>' },
            global: { mocks: { $t } }
        })
        const buttons = wrapper.findAll('button')
        expect(buttons).toHaveLength(2)
        for (const button of buttons) {
            await button.trigger('click')
        }
        expect(refresh).toHaveBeenCalledTimes(2)
        expect(wrapper.findAll('.slot').map(item => item.text())).toEqual(['false', 'true'])

        await wrapper.setProps({ loading: true })
        expect(wrapper.findAll('button').every(button => button.attributes('disabled') !== undefined)).toBe(true)
        await wrapper.setProps({ refresh: undefined })
        expect(wrapper.find('button').exists()).toBe(false)
    })

    it('links only the permitted tabs and marks the current route', () => {
        vi.spyOn(usePortal(), 'hasPerm').mockImplementation(perm => perm !== 'GET /api/docker/container/:id/stats')
        const wrapper = mount(ResourceTabs, {
            props: { resource: 'container', resourceId: 'c1' },
            global: { mocks: { $t, $route: { name: 'docker-container-logs' } }, stubs: { RouterLink: RouterLinkStub } }
        })
        const links = wrapper.findAllComponents(RouterLinkStub)
        expect(links.map(link => link.props('to'))).toEqual([
            { name: 'docker-container', params: { id: 'c1' } },
            { name: 'docker-container-logs', params: { id: 'c1' } }
        ])
        expect(links.map(link => link.classes('tab-btn-active'))).toEqual([false, true])
    })
})
