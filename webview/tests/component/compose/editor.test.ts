import { flushPromises, mount } from '@vue/test-utils'
import { AxiosError, type AxiosAdapter, type AxiosInstance } from 'axios'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { http, interceptors } from '@/service/client'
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
                    template: '<div><textarea :aria-label="filename || \'compose\'" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" /><slot name="help" /></div>'
                }
            }
        }
    })
}

describe('component/compose', () => {
    it('mounts exportable Vue components', () => {
        expectVueComponents([ComposeEditor, RedeployModal])
    })

    it('places custom hints below the editor without changing the default env help', () => {
        const global = { mocks: { $t: (key: string) => key }, stubs: { CodeEditor: true } }
        const env = mount(ComposeEditor, { props: { filename: '.env' }, global })
        const compose = mount(ComposeEditor, { slots: { help: '<p class="form-help">影响运行实例</p>' }, global })
        try {
            expect(env.get('.form-help').text()).toBe('每行 KEY=VALUE，用于 Compose 变量插值')
            expect(compose.get('.form-help').text()).toBe('影响运行实例')
            expect(compose.get('.form-help').element.previousElementSibling?.tagName).toBe('CODE-EDITOR-STUB')
            expect(compose.find('.border-amber-200').exists()).toBe(false)
        } finally {
            env.unmount()
            compose.unmount()
        }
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
            const unchanged = wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]')
            const footer = wrapper.get('.modal-footer')
            const warning = target === 'docker' ? '重建将停止并替换关联容器' : '更新将替换运行中的服务实例'
            expect(footer.text()).not.toContain('项目：actual-project')
            expect(footer.get('.modal-footer-note').text()).toBe(warning)
            expect(wrapper.get('section[aria-label="配置文件"]').text()).not.toContain(warning)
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
            expect(wrapper.get('textarea[aria-label="compose"]').element.closest('[style*="display: none"]')).not.toBeNull()
            expect(redeploy).not.toHaveBeenCalled()
            const confirm = wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]')
            expect(confirm.text()).toBe(label)
            expect(confirm.element.disabled).toBe(false)
            confirm.element.click()
            confirm.element.click()
            await flushPromises()
            expect(redeploy).toHaveBeenCalledExactlyOnceWith(target === 'docker' ? 'actual-project' : 'demo', {
                content: target === 'docker' ? 'edited' : 'original', envContent: target === 'swarm' ? '' : undefined
            })
            expect(otherRedeploy).not.toHaveBeenCalled()
            const busyConfirm = wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]')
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

    it.each(['docker', 'swarm'] as const)('keeps %s read progress out of the footer and standalone text rows', async target => {
        const inspect = vi.mocked(target === 'docker' ? api.composeDockerInspect : api.composeSwarmInspect)
        let finishRead!: (result: Awaited<ReturnType<typeof inspect>>) => void
        let finishHistory!: (result: Awaited<ReturnType<typeof api.composeHistoryList>>) => void
        inspect.mockReturnValueOnce(new Promise(resolve => { finishRead = resolve }))
        vi.mocked(api.composeHistoryList).mockReturnValueOnce(new Promise(resolve => { finishHistory = resolve }))
        const wrapper = mountEditor(target, true)
        try {
            const showing = wrapper.vm.show()
            await flushPromises()
            const confirm = wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]')
            expect(confirm.element.disabled).toBe(true)
            expect(confirm.attributes('aria-busy')).toBe('false')
            expect(confirm.find('.fa-spinner').exists()).toBe(false)
            expect(wrapper.get('.modal-footer').text()).not.toContain('正在读取配置...')
            const files = wrapper.get('section[aria-label="配置文件"]')
            expect(files.attributes('aria-busy')).toBe('true')
            expect(files.get('[role="status"][aria-label="正在读取配置..."]').find('.fa-spinner').exists()).toBe(true)
            expect(wrapper.text()).not.toContain('正在读取配置...')
            expect(wrapper.text()).not.toContain('正在重建应用...')
            finishRead({ success: true, payload: { content: 'services: {}' } })
            await flushPromises()
            const loadedFiles = wrapper.get('section[aria-label="配置文件"]')
            expect(loadedFiles.attributes('aria-busy')).toBe('false')
            expect(loadedFiles.find('[aria-label="正在读取配置..."]').exists()).toBe(false)
            expect(wrapper.get('button[aria-label="刷新部署记录"]').find('.fa-spinner').exists()).toBe(true)
            expect(wrapper.text()).not.toContain('正在加载部署记录...')
            finishHistory({ success: true, payload: [] })
            await showing
            await flushPromises()
            expect(wrapper.get('button[aria-label="刷新部署记录"]').find('.fa-spinner').exists()).toBe(false)
        } finally {
            wrapper.unmount()
        }
    })

    it.each([
        ['server message', 'compose.yml: permission denied'],
        ['HTTP status', '请求失败: 502'],
        ['network error', '网络连接失败，请检查网络'],
        ['expired session', '登录已过期，请重新登录'],
    ])('reports a Compose read failure: %s', async (failure, detail) => {
        const { default: realAPI } = await vi.importActual<typeof import('@/service/api')>('@/service/api')
        vi.mocked(api.composeDockerInspect)
            .mockResolvedValueOnce({ success: true, payload: { content: 'original' } })
            .mockImplementationOnce(realAPI.composeDockerInspect.bind(realAPI))
        vi.mocked(api.composeHistoryList).mockImplementationOnce(realAPI.composeHistoryList.bind(realAPI))
        const wrapper = mountEditor('docker', true)
        const showNotification = vi.fn()
        const clearAuth = vi.fn()
        const detach = interceptors({ token: null, sessionVersion: 0 }, { showNotification, clearAuth })
        const { defaults } = http as unknown as AxiosInstance
        const original = defaults.adapter
        const read = vi.fn<AxiosAdapter>(async config => {
            const history = config.url?.endsWith('/history')
            if (!history && failure === 'network error') {
                throw new AxiosError('read failed', 'ERR_NETWORK', config)
            }
            const status = !history && failure === 'expired session' ? 401 : 502
            const data = history ? { message: 'history storage unavailable' } : failure === 'server message' ? { message: detail } : ''
            throw new AxiosError('read failed', undefined, config, undefined, {
                status, statusText: '', config, headers: {}, data,
            })
        })
        defaults.adapter = read
        try {
            await wrapper.vm.show()
            expect(wrapper.get('[role="alert"]').text()).toBe('部署记录加载失败: history storage unavailable')
            await wrapper.get('button[title="刷新"]').trigger('click')
            await flushPromises()
            expect(read).toHaveBeenCalledTimes(2)
            if (failure === 'expired session') {
                expect(showNotification).toHaveBeenCalledExactlyOnceWith('error', detail)
                expect(clearAuth).toHaveBeenCalledOnce()
                return
            }
            expect(showNotification).not.toHaveBeenCalled()
            expect(clearAuth).not.toHaveBeenCalled()
            expect(wrapper.findAll('[role="alert"]').map(alert => alert.text())).toContain(`配置加载失败，已保留原内容: ${detail}`)
            expect(wrapper.find('.modal-footer-note [role="alert"]').exists()).toBe(false)
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label="compose"]').element.value).toBe('original')
            expect(wrapper.get('.modal-footer-actions button[aria-busy]').find('.fa-spinner').exists()).toBe(false)
            const retry = wrapper.get<HTMLButtonElement>('button[aria-label="重试加载配置"]')
            expect(wrapper.find('.modal-footer-note button').exists()).toBe(false)
            expect(retry.element.disabled).toBe(false)
            vi.mocked(api.composeDockerInspect).mockResolvedValueOnce({ success: true, payload: { content: 'reloaded' } })
            await retry.trigger('click')
            await flushPromises()
            expect(api.composeDockerInspect).toHaveBeenLastCalledWith('demo', true)
            expect(wrapper.find('.modal-footer-note [role="alert"]').exists()).toBe(false)
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label="compose"]').element.value).toBe('reloaded')
        } finally {
            defaults.adapter = original
            detach()
            wrapper.unmount()
        }
    })

    it('shows runtime configuration without redundant explanation or empty-history notes', async () => {
        vi.mocked(api.composeDockerInspect).mockResolvedValueOnce({ success: true, payload: { content: 'services: {}', source: 'runtime' } })
        vi.mocked(api.composeHistoryList).mockResolvedValueOnce({ success: true, payload: [] })
        const wrapper = mountEditor('docker', true)
        try {
            await wrapper.vm.show()
            const version = wrapper.get('section[aria-label="配置版本"]')
            expect(version.classes()).not.toContain('panel-frame')
            expect(version.find('.compose-version-toolbar').exists()).toBe(true)
            expect(version.get('select').classes()).toContain('compose-version-select')
            expect(version.text()).not.toContain('当前为运行态反推结果，建议核对后再提交')
            expect(version.text()).not.toContain('暂无部署记录')
            expect(wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]').element.disabled).toBe(true)
        } finally {
            wrapper.unmount()
        }
    })

    it.each(['docker', 'swarm'] as const)('preserves %s drafts and synchronizes the selector with editor focus', async target => {
        vi.mocked(target === 'docker' ? api.composeDockerInspect : api.composeSwarmInspect).mockResolvedValue({ success: true, payload: { content: 'original', envContent: 'MODE=old', fileModTime: 1700000000 } })
        const wrapper = mountEditor(target)
        try {
            await wrapper.vm.show()
            expect(wrapper.get<HTMLButtonElement>('button[aria-expanded="false"]').element.disabled).toBe(true)
            expect(wrapper.get('button.tab-btn:first-child').attributes('aria-pressed')).toBe('true')
            await wrapper.get('textarea[aria-label="compose"]').setValue('edited')
            expect(wrapper.get('section[aria-label="配置文件"]').text()).toContain('未提交修改')
            await wrapper.get('button.tab-btn:nth-child(2)').trigger('click')
            expect(wrapper.get('button.tab-btn:nth-child(2)').attributes('aria-pressed')).toBe('true')
            await wrapper.get('textarea[aria-label=".env"]').setValue('MODE=new')
            await wrapper.get('textarea[aria-label="compose"]').trigger('focusin')
            expect(wrapper.get('button.tab-btn:first-child').attributes('aria-pressed')).toBe('true')
            await wrapper.get('textarea[aria-label=".env"]').trigger('focusin')
            expect(wrapper.get('button.tab-btn:nth-child(2)').attributes('aria-pressed')).toBe('true')
            await wrapper.get('button.tab-btn:first-child').trigger('click')
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label="compose"]').element.value).toBe('edited')
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label=".env"]').element.value).toBe('MODE=new')
            await wrapper.get('button[aria-expanded="false"]').trigger('click')
            const version = wrapper.get('section[aria-label="配置版本"]')
            expect(version.text()).toContain(new Date(1700000000 * 1000).toLocaleString(usePortal().localeMeta.tag, { hour12: false }))
            expect(version.text()).not.toContain('文件更新时间')
            expect(version.findAll('p.text-xs')).toHaveLength(0)
            expect(wrapper.findAllComponents(ConfigDiff)).toHaveLength(2)
            await wrapper.vm.show()
            expect(wrapper.findAll('button[aria-pressed]')[0]?.attributes('aria-pressed')).toBe('true')
        } finally {
            wrapper.unmount()
        }
    })

    it('keeps drafts until a version switch is explicitly confirmed', async () => {
        vi.mocked(api.composeDockerInspect).mockResolvedValueOnce({ success: true, payload: { content: 'current', envContent: 'MODE=current', fileModTime: 1700000000 } })
        vi.mocked(api.composeHistoryList).mockResolvedValueOnce({
            success: true, payload: [{ id: 'before', time: '2026-12-09T00:00:00Z', action: 'snapshot', success: true, hasSnapshot: true }]
        })
        vi.mocked(api.composeHistoryInspect).mockResolvedValueOnce({ success: true, payload: { content: 'saved', envContent: 'MODE=saved', fileModTime: 1600000000 } })
        const wrapper = mountEditor('docker', true)
        const portal = usePortal()
        try {
            await wrapper.vm.show()
            const currentLabel = wrapper.get('option[value=""]').text()
            expect(currentLabel).toContain(new Date(1700000000 * 1000).toLocaleString(portal.localeMeta.tag, { hour12: false }))
            await wrapper.get('textarea[aria-label="compose"]').setValue('draft')
            await wrapper.get('button[title="刷新"]').trigger('click')
            expect(portal.confirm.icon).toBe('fa-rotate')
            portal.closeConfirm()
            await wrapper.get('select').setValue('before')
            expect(portal.confirm.icon).toBe('fa-right-left')
            expect(api.composeHistoryInspect).not.toHaveBeenCalled()
            expect(wrapper.find('.modal-warning').exists()).toBe(false)
            expect(portal.confirm.show).toBe(true)
            expect(portal.confirm.title).toBe('放弃修改并切换')
            expect(portal.confirm.message).toBe('当前修改尚未提交，切换配置将丢弃这些修改。')
            expect(portal.confirm.confirmText).toBe('切换配置')
            expect(portal.confirm.danger).toBe(true)
            expect(wrapper.get<HTMLSelectElement>('select').element.value).toBe('')
            expect(wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]').element.disabled).toBe(false)
            expect(wrapper.get('button[title="刷新"]').attributes('disabled')).toBeUndefined()
            portal.closeConfirm()
            await flushPromises()
            expect(api.composeHistoryInspect).not.toHaveBeenCalled()
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label="compose"]').element.value).toBe('draft')
            await wrapper.get('select').setValue('before')
            expect(portal.confirm.show).toBe(true)
            await portal.handleConfirm()
            await flushPromises()
            expect(api.composeHistoryInspect).toHaveBeenCalledExactlyOnceWith('docker', 'demo', 'before')
            expect(portal.confirm.show).toBe(false)
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label="compose"]').element.value).toBe('saved')
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label=".env"]').element.value).toBe('MODE=saved')
            expect(wrapper.get('.modal-footer-actions button[aria-busy]').text()).toBe('使用此配置重建')
            expect(wrapper.get('option[value=""]').text()).toBe(currentLabel)
            const note = wrapper.get('.modal-footer-note')
            expect(note.text()).toContain('数据卷与数据库内容不会恢复')
            expect(note.text()).not.toContain('重建将停止并替换关联容器')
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
            const confirm = wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]')
            expect(confirm.text()).toBe('使用此配置更新')
            expect(confirm.element.disabled).toBe(false)
            expect(wrapper.get('.modal-footer-note').text()).toContain('数据卷与数据库内容不会恢复')
            expect(wrapper.get('section[aria-label="配置文件"]').text()).not.toContain('数据卷与数据库内容不会恢复')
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
            expect(wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]').element.disabled).toBe(true)
            await wrapper.get('button[title="刷新"]').trigger('click')
            await flushPromises()
            expect(inspect).toHaveBeenLastCalledWith('demo', true)
            await wrapper.get('button[aria-expanded="false"]').trigger('click')
            expect(wrapper.findAllComponents(ConfigDiff)).toHaveLength(1)
            expect(wrapper.getComponent(ConfigDiff).props()).toMatchObject({ filename: 'compose.yml', before: 'current', after: 'from-runtime' })
            expect(wrapper.text()).toContain('不代表实时配置或部署结果')
            const confirm = wrapper.get<HTMLButtonElement>('.modal-footer-actions button[aria-busy]')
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
            await wrapper.get('.modal-footer-actions button[aria-busy]').trigger('click')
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
