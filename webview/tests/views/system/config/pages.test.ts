import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import Alert from '@/views/system/config/alert.vue'
import Auth from '@/views/system/config/auth.vue'
import Gateway from '@/views/system/config/gateway.vue'
import Integrations from '@/views/system/config/integrations.vue'
import Metrics from '@/views/system/config/metrics.vue'
import Service from '@/views/system/config/service.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/system/config', () => {
    it('exports all config groups', () => {
        expectVueComponents([Alert, Auth, Gateway, Integrations, Metrics, Service])
    })

    it.each([
        ['', ['基础服务', 'JWT 令牌', '高级开关']],
        ['node-1', ['基础服务', '高级开关']],
    ])('shows the service sections available for node %s', (nodeId, headings) => {
        const pinia = createPinia()
        usePortal(pinia).currentNodeId = nodeId
        const wrapper = mount(Service, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key } },
        })
        try {
            expect(wrapper.findAll('h2').map(title => title.text())).toEqual(headings)
            const advanced = wrapper.get('section:last-child').text()
            expect(advanced).toContain('Debug 模式')
            expect(advanced.includes('API 文档')).toBe(!nodeId)
        } finally {
            wrapper.unmount()
        }
    })

    it('shows a translated local error when copying the metrics URL fails', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(perm => perm === 'GET /api/metrics/host')
        const notify = vi.spyOn(portal, 'showNotification')
        const writeText = vi.fn().mockRejectedValue(new DOMException('Clipboard permission denied', 'NotAllowedError'))
        vi.stubGlobal('navigator', { languages: ['en'], clipboard: { writeText } })
        const wrapper = mount(Metrics, {
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string) => key === '复制失败，请手动复制' ? 'Copy failed, please copy manually' : key },
            },
        })
        try {
            await wrapper.get('button[title="复制地址"]').trigger('click')
            await flushPromises()
            expect(writeText).toHaveBeenCalledWith(expect.stringContaining('/api/metrics/host'))
            expect(notify).toHaveBeenCalledExactlyOnceWith('error', 'Copy failed, please copy manually')
        } finally {
            wrapper.unmount()
            vi.unstubAllGlobals()
            vi.restoreAllMocks()
        }
    })
})
