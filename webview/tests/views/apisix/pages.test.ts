import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'
import api from '@/service/api'

import Consumers from '@/views/apisix/consumers.vue'
import PluginConfigs from '@/views/apisix/plugin-configs.vue'
import Routes from '@/views/apisix/routes.vue'
import SSLs from '@/views/apisix/ssls.vue'
import Upstreams from '@/views/apisix/upstreams.vue'
import Whitelist from '@/views/apisix/whitelist.vue'
import { expectVueComponents } from '../../support/component'

vi.mock('@/service/api', () => {
    const emptyList = { success: true, payload: [] }
    return {
        default: {
            apisixConsumerList: vi.fn().mockResolvedValue(emptyList),
            apisixPluginConfigList: vi.fn().mockResolvedValue(emptyList),
            apisixRouteList: vi.fn().mockResolvedValue(emptyList),
            apisixSSLList: vi.fn().mockResolvedValue(emptyList),
            apisixUpstreamList: vi.fn().mockResolvedValue(emptyList),
            apisixWhitelistInspect: vi.fn().mockResolvedValue(emptyList),
        },
    }
})

describe('views/apisix', () => {
    it('exports all APISIX pages', () => {
        expectVueComponents([Consumers, PluginConfigs, Routes, SSLs, Upstreams, Whitelist])
    })

    it('refreshes routes without waiting for upstreams and ignores stale upstream results', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const oldRoute = { id: 'old', name: 'Old', status: 1, priority: 0, enable_websocket: false, upstream_id: 'upstream' }
        const newRoute = { ...oldRoute, id: 'created', name: 'Created' }
        const list = vi.spyOn(api, 'apisixRouteList')
            .mockResolvedValueOnce({ success: true, payload: [oldRoute] })
            .mockResolvedValue({ success: true, payload: [oldRoute, newRoute] })
        let finishUpstreams!: (value: Awaited<ReturnType<typeof api.apisixUpstreamList>>) => void
        vi.spyOn(api, 'apisixUpstreamList')
            .mockReturnValueOnce(new Promise(resolve => { finishUpstreams = resolve }))
            .mockResolvedValue({ success: true, payload: [{ id: 'upstream', name: 'Current upstream', type: 'roundrobin' }] })
        const wrapper = mount(Routes, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { RouteEditModal: true } },
        })
        try {
            await flushPromises()
            wrapper.getComponent({ name: 'RouteEditModal' }).vm.$emit('success')
            await flushPromises()
            expect(list).toHaveBeenCalledTimes(2)
            expect(wrapper.text()).toContain('Created')
            expect(wrapper.text()).toContain('Current upstream')
            finishUpstreams({ success: true, payload: [{ id: 'upstream', name: 'Stale upstream', type: 'roundrobin' }] })
            await flushPromises()
            expect(wrapper.text()).toContain('Current upstream')
            expect(wrapper.text()).not.toContain('Stale upstream')
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
