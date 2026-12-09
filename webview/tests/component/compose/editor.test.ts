import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ComposeDeployTarget } from '@/service/types'

import ComposeEditor from '@/component/compose/compose-editor.vue'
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

    it('only allows deploying unedited runtime config after explicitly regenerating it', async () => {
        const runtime = { content: 'from-runtime', source: 'runtime' as const }
        const inspect = vi.mocked(api.composeDockerInspect)
            .mockResolvedValueOnce({ success: true, payload: runtime })
            .mockResolvedValueOnce({ success: true, payload: runtime })
        const redeploy = vi.mocked(api.composeDockerRedeploy).mockResolvedValueOnce({ success: true })
        const wrapper = mountEditor('docker')
        try {
            await wrapper.vm.show()
            expect(wrapper.get<HTMLButtonElement>('button.btn-emerald').element.disabled).toBe(true)
            await wrapper.get('button[title="刷新"]').trigger('click')
            await flushPromises()
            expect(inspect).toHaveBeenLastCalledWith('demo', true)
            const confirm = wrapper.get<HTMLButtonElement>('button.btn-emerald')
            expect(confirm.element.disabled).toBe(false)
            await confirm.trigger('click')
            expect(redeploy).toHaveBeenCalledExactlyOnceWith('demo', { content: 'from-runtime', envContent: undefined })
        } finally {
            wrapper.unmount()
        }
    })
})
