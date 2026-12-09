import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ComposeDeployTarget } from '@/service/types'

import ComposeEditor from '@/component/compose/compose-editor.vue'
import ConfigDiff from '@/component/compose/config-diff.vue'
import RedeployModal from '@/component/compose/redeploy-modal.vue'
import { expectVueComponents } from '../../support/component'

vi.mock('@/service/api', () => ({
    default: {
        composeDockerInspect: vi.fn(),
        composeSwarmInspect: vi.fn(),
        composeDockerRedeploy: vi.fn(),
        composeSwarmRedeploy: vi.fn(),
        composeHistoryInspect: vi.fn(),
        composeHistoryList: vi.fn()
    }
}))

function mountEditor(target: ComposeDeployTarget, canReadHistory = false) {
    const pinia = createPinia()
    vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(canReadHistory)
    return mount(RedeployModal, {
        props: { target, resourceName: 'demo', title: '编辑配置', warning: '更新会影响运行中的实例', refreshTitle: '刷新', successMessage: '已更新' },
        global: {
            plugins: [pinia],
            mocks: { $t: (key: string, value: string) => key.replace('{0}', value) },
            stubs: {
                Teleport: true,
                ComposeEditor: {
                    props: ['modelValue', 'filename'],
                    template: '<textarea :aria-label="filename || \'compose\'" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />'
                }
            }
        }
    })
}

describe('component/compose', () => {
    it('mounts exportable Vue components', () => {
        expectVueComponents([ComposeEditor, RedeployModal])
    })

    it.each([
        { target: 'docker', label: '更新并重建' },
        { target: 'swarm', label: '提交更新' }
    ] as const)('submits $target edits on the first confirmation', async ({ target, label }) => {
        const inspect = vi.mocked(target === 'docker' ? api.composeDockerInspect : api.composeSwarmInspect)
        const redeploy = vi.mocked(target === 'docker' ? api.composeDockerRedeploy : api.composeSwarmRedeploy)
        const otherRedeploy = target === 'docker' ? api.composeSwarmRedeploy : api.composeDockerRedeploy
        inspect.mockResolvedValueOnce({ success: true, payload: { content: 'original', envContent: 'MODE=old', projectName: 'actual-project' } })
        type Result = Awaited<ReturnType<typeof redeploy>>
        let finish!: (result: Result) => void
        redeploy.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
        const wrapper = mountEditor(target)
        try {
            await wrapper.vm.show()
            const unchanged = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            const footer = unchanged.element.parentElement
            expect(footer?.textContent).toContain('项目：actual-project')
            expect(footer?.textContent).toContain('更新会影响运行中的实例')
            expect(unchanged.element.disabled).toBe(true)
            unchanged.element.click()
            expect(redeploy).not.toHaveBeenCalled()

            if (target === 'docker') {
                await wrapper.get('textarea[aria-label="compose"]').setValue('edited')
                await wrapper.get('textarea[aria-label=".env"]').setValue('MODE=changed')
                await wrapper.get('textarea[aria-label=".env"]').setValue('MODE=old')
            } else {
                await wrapper.get('textarea[aria-label=".env"]').setValue('')
            }
            const toggle = wrapper.get('button[aria-expanded="false"]')
            expect(toggle.text()).toBe('查看改动')
            expect(wrapper.findComponent(ConfigDiff).exists()).toBe(false)
            await toggle.trigger('click')
            const diff = wrapper.getComponent(ConfigDiff)
            expect(wrapper.findAllComponents(ConfigDiff)).toHaveLength(1)
            expect(diff.props()).toMatchObject(target === 'docker'
                ? { filename: 'compose.yml', before: 'original', after: 'edited' }
                : { filename: '.env', before: 'MODE=old', after: '' })
            expect(toggle.text()).toBe('返回编辑')
            expect(wrapper.get('textarea[aria-label="compose"]').isVisible()).toBe(false)
            expect(redeploy).not.toHaveBeenCalled()
            const confirm = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            expect(confirm.text()).toBe(label)
            expect(confirm.element.disabled).toBe(false)
            confirm.element.click()
            confirm.element.click()
            await flushPromises()
            expect(redeploy).toHaveBeenCalledExactlyOnceWith(target === 'docker' ? 'actual-project' : 'demo', {
                content: target === 'docker' ? 'edited' : 'original', envContent: target === 'swarm' ? '' : undefined
            })
            expect(otherRedeploy).not.toHaveBeenCalled()
            const busyConfirm = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            expect(busyConfirm.text()).toBe(label)
            expect(busyConfirm.element.disabled).toBe(true)
            expect(busyConfirm.attributes('aria-busy')).toBe('true')
            expect(busyConfirm.find('.fa-spinner').exists()).toBe(true)
            expect(wrapper.get<HTMLButtonElement>('button[aria-label="关闭"]').element.disabled).toBe(true)
            finish({ success: true })
            await flushPromises()
            expect(wrapper.emitted('success')).toHaveLength(1)
            expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })

    it('applies an explicitly selected snapshot with its .env without further edits', async () => {
        vi.mocked(api.composeSwarmInspect).mockResolvedValueOnce({ success: true, payload: { content: 'current', envContent: 'MODE=current' } })
        vi.mocked(api.composeHistoryList).mockResolvedValueOnce({
            success: true, payload: [{ id: 'before', time: '2026-12-09T00:00:00Z', action: 'snapshot', success: true, hasSnapshot: true }]
        })
        vi.mocked(api.composeHistoryInspect).mockResolvedValueOnce({ success: true, payload: { content: 'saved' } })
        const redeploy = vi.mocked(api.composeSwarmRedeploy).mockResolvedValueOnce({ success: true })
        const wrapper = mountEditor('swarm', true)
        try {
            await wrapper.vm.show()
            await wrapper.get('select').setValue('before')
            await flushPromises()
            await wrapper.get('button[aria-expanded="false"]').trigger('click')
            const [composeDiff, envDiff] = wrapper.findAllComponents(ConfigDiff)
            expect(composeDiff?.props()).toMatchObject({ filename: 'compose.yml', before: 'current', after: 'saved' })
            expect(envDiff?.props()).toMatchObject({ filename: '.env', before: 'MODE=current', after: '' })
            const confirm = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            expect(confirm.text()).toBe('使用此配置更新')
            expect(confirm.element.disabled).toBe(false)
            expect(confirm.element.parentElement?.textContent).toContain('数据卷与数据库内容不会恢复')
            await confirm.trigger('click')
            expect(redeploy).toHaveBeenCalledExactlyOnceWith('demo', { content: 'saved', envContent: '' })
        } finally {
            wrapper.unmount()
        }
    })

    it('shows line numbers, escapes text, and marks a missing final newline', async () => {
        const wrapper = mount(ConfigDiff, {
            props: { filename: 'compose.yml', before: 'first\nold\n', after: 'first\n<img>' },
            global: { mocks: { $t: (key: string, value: string) => key.replace('{0}', value) } }
        })
        try {
            const rows = wrapper.findAll('tbody tr').map(row => row.findAll('td').map(cell => cell.text()))
            expect(rows).toContainEqual(['2', '', '-old'])
            expect(rows).toContainEqual(['', '2', '+<img>'])
            expect(wrapper.find('img').exists()).toBe(false)
            expect(wrapper.text()).toContain('文件末尾无换行')
            expect(wrapper.find('tr.text-emerald-700').exists()).toBe(true)
            expect(wrapper.find('tr.text-red-700').exists()).toBe(true)
            await wrapper.setProps({ after: 'x\n'.repeat(401) })
            expect(wrapper.find('table').exists()).toBe(false)
            expect(wrapper.text()).toContain('仍可继续编辑或提交')
        } finally {
            wrapper.unmount()
        }
    })

    it.each(['docker', 'swarm'] as const)('does not show or submit an externally changed .env after regenerating %s config', async target => {
        const inspect = vi.mocked(target === 'docker' ? api.composeDockerInspect : api.composeSwarmInspect)
            .mockResolvedValueOnce({ success: true, payload: { content: 'current', envContent: 'LOG_LEVEL=info' } })
            .mockResolvedValueOnce({ success: true, payload: { content: 'from-runtime', envContent: 'LOG_LEVEL=debug', source: 'runtime' } })
        const redeploy = vi.mocked(target === 'docker' ? api.composeDockerRedeploy : api.composeSwarmRedeploy).mockResolvedValueOnce({ success: true })
        const wrapper = mountEditor(target)
        try {
            await wrapper.vm.show()
            expect(wrapper.get<HTMLButtonElement>('button.btn-emerald').element.disabled).toBe(true)
            await wrapper.get('button[title="刷新"]').trigger('click')
            await flushPromises()
            expect(inspect).toHaveBeenLastCalledWith('demo', true)
            await wrapper.get('button[aria-expanded="false"]').trigger('click')
            expect(wrapper.findAllComponents(ConfigDiff)).toHaveLength(1)
            expect(wrapper.getComponent(ConfigDiff).props()).toMatchObject({ filename: 'compose.yml', before: 'current', after: 'from-runtime' })
            expect(wrapper.text()).toContain('已读取配置 → 待提交配置')
            expect(wrapper.text()).toContain('不代表实时配置或部署结果')
            const confirm = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            expect(confirm.element.disabled).toBe(false)
            await confirm.trigger('click')
            expect(redeploy).toHaveBeenCalledExactlyOnceWith('demo', { content: 'from-runtime', envContent: undefined })
        } finally {
            wrapper.unmount()
        }
    })

    it.each(['LOG_LEVEL=info', ''])('compares an explicit .env edit %j against the latest read after regenerating config', async envContent => {
        vi.mocked(api.composeDockerInspect)
            .mockResolvedValueOnce({ success: true, payload: { content: 'current', envContent: 'LOG_LEVEL=info' } })
            .mockResolvedValueOnce({ success: true, payload: { content: 'from-runtime', envContent: 'LOG_LEVEL=debug', source: 'runtime' } })
        const redeploy = vi.mocked(api.composeDockerRedeploy).mockResolvedValueOnce({ success: true })
        const wrapper = mountEditor('docker')
        try {
            await wrapper.vm.show()
            await wrapper.get('button[title="刷新"]').trigger('click')
            await flushPromises()
            await wrapper.get('textarea[aria-label=".env"]').setValue(envContent)
            await wrapper.get('button[aria-expanded="false"]').trigger('click')
            const diffs = wrapper.findAllComponents(ConfigDiff)
            expect(diffs).toHaveLength(2)
            expect(diffs[1]?.props()).toMatchObject({ filename: '.env', before: 'LOG_LEVEL=debug', after: envContent })
            await wrapper.get('button.btn-emerald').trigger('click')
            expect(redeploy).toHaveBeenCalledExactlyOnceWith('demo', { content: 'from-runtime', envContent })
        } finally {
            wrapper.unmount()
        }
    })

    it.each([
        { before: '', after: 'new\n', heading: '@@ -0,0 +1,1 @@', cells: ['', '1', '+new'] },
        { before: 'old\n', after: '', heading: '@@ -1,1 +0,0 @@', cells: ['1', '', '-old'] }
    ])('uses standard zero-length ranges for $heading', ({ before, after, heading, cells }) => {
        const wrapper = mount(ConfigDiff, {
            props: { filename: '.env', before, after },
            global: { mocks: { $t: (key: string) => key } }
        })
        try {
            const rows = wrapper.findAll('tbody tr').map(row => row.findAll('td').map(cell => cell.text()))
            expect(rows).toContainEqual([heading])
            expect(rows).toContainEqual(cells)
        } finally {
            wrapper.unmount()
        }
    })
})
