import { flushPromises, mount } from '@vue/test-utils'
import { assert, describe, expect, it } from 'vitest'
import { h } from 'vue'

import type { UpstreamTarget } from '@/helper/upstream-targets'

import BaseModal from '@/component/modal.vue'
import UpstreamTargetSelect from '@/component/upstream/upstream-target-select.vue'
import { expectVueComponents } from '../../support/component'

const sampleTargets: UpstreamTarget[] = [
    {
        key: 'local:c1',
        nodeId: '',
        kind: 'local_container',
        selectable: true,
        host: 'nginx',
        defaultPort: '80',
        ports: [{ port: '80', proto: 'tcp' }],
        title: 'nginx',
        subtitle: 'running · c1',
        state: 'running',
        conflict: true,
        searchText: 'nginx c1 sdnet',
    },
    {
        key: 'swarm:s1',
        nodeId: '',
        kind: 'swarm_service',
        selectable: true,
        host: 'api-svc',
        defaultPort: '8080',
        ports: [{ port: '8080', proto: 'tcp' }],
        title: 'api-svc',
        subtitle: '2/2 · sdnet',
        searchText: 'api-svc s1 sdnet',
    },
    {
        key: 'remote:n2:r1',
        kind: 'remote_overlay',
        nodeId: 'n2',
        nodeName: '节点 B',
        selectable: true,
        host: 'worker-b',
        defaultPort: '3000',
        ports: [{ port: '3000', proto: 'tcp' }],
        title: 'worker-b',
        subtitle: 'running · r1 · compose-app',
        state: 'running',
        searchText: 'worker-b r1 节点 b sdnet compose-app',
    },
    {
        key: 'unreachable:n2:r2',
        kind: 'remote_unreachable',
        nodeId: 'n2',
        nodeName: '节点 B',
        selectable: false,
        host: '',
        defaultPort: '',
        ports: [],
        title: 'isolated-db',
        subtitle: '节点 B',
        disabledReason: '未加入共享网络',
        searchText: 'isolated-db r2 节点 b',
    },
]

describe('component/upstream/upstream-target-select', () => {
    it('exports UpstreamTargetSelect', () => {
        expectVueComponents([UpstreamTargetSelect])
    })

    it('hides filter tabs when only a single source exists', async () => {
        const wrapper = mount(UpstreamTargetSelect, {
            props: { modelValue: '', targets: [sampleTargets[0]] },
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await wrapper.get('input[role="combobox"]').trigger('focus')
            expect(wrapper.findAll('button.btn-proto')).toHaveLength(0)
        } finally {
            wrapper.unmount()
        }
    })

    it('opens a prefilled host for browsing and only filters by text after typing', async () => {
        const wrapper = mount(UpstreamTargetSelect, {
            props: { modelValue: 'nginx', targets: sampleTargets },
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            const input = wrapper.get<HTMLInputElement>('input[role="combobox"]')
            await input.trigger('focus')
            await wrapper.get('button[title="节点 B"]').trigger('click')
            expect(input.element.value).toBe('nginx')
            expect(wrapper.get('[role="option"]').text()).toContain('worker-b')
            expect(wrapper.emitted('update:modelValue')).toBeUndefined()
            await input.setValue('missing')
            expect(wrapper.find('[role="option"]').exists()).toBe(false)
            await input.setValue('work')
            await wrapper.get('[role="option"]').trigger('click')
            expect(wrapper.emitted('select-target')?.[0][0]).toMatchObject({ nodeId: 'n2', host: 'worker-b' })
        } finally {
            wrapper.unmount()
        }
    })

    it('keeps keyboard focus on the network control in an open dialog', async () => {
        const targets = [{ ...sampleTargets[0], networks: ['ovnet', 'bridge'] }]
        const wrapper = mount(BaseModal, {
            attachTo: document.body,
            props: { modelValue: false },
            slots: { default: () => h(UpstreamTargetSelect, { targets }) },
            global: { mocks: { $t: (key: string) => key } },
        })
        try {
            await wrapper.setProps({ modelValue: true })
            await flushPromises()
            const input = document.querySelector<HTMLInputElement>('input[role="combobox"]')
            assert(input)
            input.focus()
            await flushPromises()
            const select = document.querySelector<HTMLSelectElement>('select[aria-label="网络"]')
            assert(select)
            input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }))
            expect(document.activeElement === select).toBe(true)
            select.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
            await flushPromises()
            expect(document.activeElement === input).toBe(true)
            expect(input.getAttribute('aria-expanded')).toBe('false')
            expect(wrapper.emitted('cancel')).toBeUndefined()
        } finally {
            wrapper.unmount()
        }
    })

    it('separates the controller and same-name nodes by ID while keeping network and search filters scoped', async () => {
        const peer = (nodeId: string, nodeName: string, host: string): UpstreamTarget => ({
            ...sampleTargets[2],
            nodeId, nodeName, host, title: host, key: `remote:${nodeId}:r1`,
            networks: ['ovnet', nodeId || 'bridge'], searchText: host,
        })
        const targets = [
            peer('', '中控', 'central-web'),
            peer('node-b', '深圳', 'api-b'),
            peer('node-c', '深圳', 'api-c'),
        ]
        const wrapper = mount(UpstreamTargetSelect, {
            props: { targets },
            global: {
                mocks: { $t: (key: string) => key === '中控' ? 'Controller' : key },
                stubs: { Teleport: true },
            },
        })
        try {
            const input = wrapper.get('input[role="combobox"]')
            await input.trigger('focus')
            const tabs = wrapper.findAll('button[aria-pressed]')
            expect(tabs.map(tab => tab.text())).toEqual(['全部', 'Controller 1', '深圳 · node-b 1', '深圳 · node-c 1'])
            await tabs[3].trigger('click')
            await wrapper.get('select').setValue('ovnet')
            await input.setValue('api')
            expect(wrapper.get('[role="option"]').text()).toContain('api-c')
            expect(wrapper.text()).not.toContain('api-b')
            await wrapper.setProps({ targets: targets.slice(0, 2) })
            expect(wrapper.get('button[aria-pressed="true"]').text()).toBe('全部')
            expect(wrapper.get('[role="option"]').text()).toContain('api-b')
        } finally {
            wrapper.unmount()
        }
    })

    it('filters selectable and unavailable containers by node without mixing in another node', async () => {
        const wrapper = mount(UpstreamTargetSelect, {
            props: {
                modelValue: '',
                targets: [
                    ...sampleTargets,
                    {
                        ...sampleTargets[3], key: 'unreachable:n3:r3', nodeId: 'n3', nodeName: '节点 C',
                        title: 'isolated-c', subtitle: '节点 C', searchText: 'isolated-c',
                    }
                ],
            },
            global: {
                mocks: {
                    $t: (key: string, ...args: Array<string | number>) =>
                        key.replace(/\{(\d+)\}/g, (_, i) => String(args[Number(i)] ?? '')),
                },
                stubs: { Teleport: true },
            },
        })
        try {
            await wrapper.get('input[role="combobox"]').trigger('focus')
            const tabs = wrapper.findAll('button.btn-proto')
            expect(tabs.map(b => b.text())).toEqual(['全部', '本机 1', 'Swarm 1', '节点 B 2', '节点 C 1'])
            expect(wrapper.text()).toContain('同名冲突')
            await tabs[3].trigger('click')
            expect(wrapper.text()).toContain('不可直连的远程容器 (1)')
            expect(wrapper.text()).not.toContain('isolated-db')

            // 展开不可直连容器，确认是 disabled
            await wrapper.get('button[aria-expanded="false"]').trigger('click')
            expect(wrapper.text()).toContain('isolated-db')
            const disabledItem = wrapper.findAll('button.select-item[disabled]')
            expect(disabledItem).toHaveLength(1)
            expect(disabledItem[0].text()).toContain('未加入共享网络')

            await tabs[4].trigger('click')
            expect(wrapper.text()).toContain('isolated-c')
            expect(wrapper.text()).not.toContain('isolated-db')
            expect(wrapper.findAll('button.select-item-primary')).toHaveLength(0)

            await tabs[3].trigger('click')
            const remoteOption = wrapper.findAll('button.select-item-primary')
            expect(remoteOption).toHaveLength(1)
            await remoteOption[0].trigger('click')
            expect(wrapper.emitted('select-target')?.[0]?.[0]).toMatchObject({ host: 'worker-b', defaultPort: '3000' })
            expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['worker-b'])
        } finally {
            wrapper.unmount()
        }
    })
})
