import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import Nodes from '@/views/node/nodes.vue'
import Portmaps from '@/views/node/portmaps.vue'
import { expectVueComponents } from '../../support/component'

vi.mock('@/service/api', () => ({
    default: {
        nodeList: vi.fn().mockResolvedValue({ payload: [] }),
        monitorHostInspect: vi.fn().mockResolvedValue({
            payload: { data: { system: { hostName: 'center-host', platform: 'linux', kernelArch: 'arm64' } } }
        }),
        overviewCurrentVersion: vi.fn().mockResolvedValue({ payload: { current: '2.11.0' } })
    }
}))

describe('views/node', () => {
    it('exports node management pages', () => {
        expectVueComponents([Nodes, Portmaps])
    })

    it('requires version and update grants and keeps remote Docker independent from local availability', async () => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        portal.initialized = true
        portal.permissionsLoaded = true
        portal.serviceAvailability.node = true
        portal.permissions = ['GET /api/node/nodes', 'GET /api/overview/version']
        const wrapper = mount(Nodes, {
            global: {
                plugins: [pinia], mocks: { $t: (key: string) => key },
                stubs: { NodeActions: true, NodeCreateModal: true, NodeEditModal: true, NodeUpgradeModal: true },
            },
        })
        try {
            await flushPromises()
            expect(wrapper.find('node-upgrade-modal-stub').exists()).toBe(false)
            portal.permissions.push('GET /api/docker/containers', 'POST /api/docker/container', 'POST /api/node')
            await wrapper.vm.$nextTick()
            expect(portal.hasPerm('POST /api/docker/container')).toBe(false)
            expect(wrapper.find('node-upgrade-modal-stub').exists()).toBe(true)
            const desktop = wrapper.get('.toolbar-desktop .action-group')
            const mobile = wrapper.get('.toolbar-mobile .action-group-sm')
            const desktopOrder = desktop.findAll('input, button:not(.page-search-toggle)').map(control => control.element.tagName === 'INPUT' ? '搜索' : control.text())
            expect(desktopOrder).toEqual(['搜索', '刷新', '节点更新', '接入节点'])
            expect(mobile.findAll('button').map(button => button.attributes('title'))).toEqual(['刷新', '节点更新', '接入节点'])
            portal.permissions = ['GET /api/node/nodes', 'POST /api/overview/upgrade']
            await wrapper.vm.$nextTick()
            expect(wrapper.find('node-upgrade-modal-stub').exists()).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })

    it.each([true, false])('shows a read-only controller when metadata permission is %s', async allowed => {
        vi.clearAllMocks()
        const pinia = createPinia()
        const portal = usePortal(pinia)
        portal.initialized = true
        vi.spyOn(portal, 'hasPerm').mockImplementation(key => allowed && ['GET /api/monitor/host', 'GET /api/overview/version'].includes(key))
        const wrapper = mount(Nodes, {
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string) => key },
                stubs: { NodeActions: true, NodeCreateModal: true, NodeEditModal: true }
            }
        })
        try {
            await flushPromises()
            const desktop = wrapper.get('tbody')
            const mobile = wrapper.get('.card-list-mobile')
            const desktopName = desktop.get('tr:first-child td:first-child')
            const mobileName = mobile.get('.card-info')
            expect(desktopName.get('.item-title').text()).toBe('中控')
            expect(mobileName.get('.item-title-sm').text()).toBe('中控')
            for (const name of [desktopName, mobileName]) {
                expect(name.findAll('.item-subtitle').map(subtitle => subtitle.text())).toEqual(allowed ? ['center-host'] : [])
            }
            expect(desktop.text()).toContain('接入节点')
            expect(wrapper.find('node-actions-stub').exists()).toBe(false)
            expect(desktop.get('tr:first-child td:last-child').text()).toBe('')
            expect(api.monitorHostInspect).toHaveBeenCalledTimes(Number(allowed))
            expect(api.overviewCurrentVersion).toHaveBeenCalledTimes(Number(allowed))
            expect(desktop.findAll('tr:first-child td').slice(2, 4).map(cell => cell.text()))
                .toEqual(allowed ? ['linux / arm64', '2.11.0'] : ['-', '-'])

            vi.mocked(api.nodeList).mockResolvedValueOnce({ success: true, payload: [{
                id: 'agent00001', name: '受管机', hostname: 'agent-host', os: 'linux', arch: 'amd64',
                status: 'active', online: true, latency: 5, negotiated: false, createdAt: '2026-12-23T00:00:00Z'
            }] })
            await portal.nodeLoad(true)
            expect(desktop.findAll('.item-title').map(title => title.text())).toEqual(['中控', '受管机'])
            expect(mobile.findAll('.item-title-sm').map(title => title.text())).toEqual(['中控', '受管机'])
            expect(desktop.findAll('node-actions-stub')).toHaveLength(1)
            expect(mobile.findAll('node-actions-stub')).toHaveLength(1)

            await wrapper.get('.mobile-search input').setValue(allowed ? 'center-host' : '中控')
            expect(desktop.findAll('.item-title').map(title => title.text())).toEqual(['中控'])
            await wrapper.get('.mobile-search input').setValue('not-a-match')
            expect(wrapper.text()).toContain('未找到匹配节点')
        } finally {
            wrapper.unmount()
        }
    })
})
