import { flushPromises, mount } from '@vue/test-utils'
import { load } from 'js-yaml'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ComposeDeployTarget } from '@/service/types'

import Deploy from '@/views/compose/deploy.vue'
import Marketplace from '@/views/compose/marketplace.vue'
import * as pick from '@/views/compose/marketplace-pick'
import { expectVueComponents } from '../../support/component'

vi.mock('@/service/api', () => ({
    default: { composeDockerDeploy: vi.fn(), composeSwarmDeploy: vi.fn() }
}))

function mountDeploy(target: ComposeDeployTarget) {
    const pinia = createPinia()
    const portal = usePortal(pinia)
    portal.initialized = true
    Object.assign(portal.serviceAvailability, { compose: true, docker: true, swarm: true })
    portal.permissions = ['POST /api/compose/docker', 'POST /api/compose/swarm']
    return mount(Deploy, {
        props: { target },
        global: {
            plugins: [pinia],
            mocks: {
                $t: (key: string, ...values: unknown[]) => key.replace(/\{(\d+)\}/g, (_, index: string) => String(values[Number(index)])),
                $router: { push: vi.fn() }
            },
            stubs: {
                ComposeEditor: {
                    name: 'ComposeEditor',
                    props: ['modelValue', 'filename', 'disabled', 'lineWrapping', 'height'],
                    template: '<div><div class="cm-editor" :style="{ height }"><textarea :aria-label="filename || \'compose.yml\'" :value="modelValue" :disabled="disabled" @input="$emit(\'update:modelValue\', $event.target.value)" /></div><slot name="help" /></div>'
                }
            }
        }
    })
}

describe('views/compose', () => {
    it('exports deploy and marketplace pages', () => {
        expectVueComponents([Deploy, Marketplace])
    })

    it.each(['docker', 'swarm'] as const)('validates %s deployment on submit and notifies instead of disabling the button', async target => {
        const deploy = vi.mocked(target === 'swarm' ? api.composeSwarmDeploy : api.composeDockerDeploy)
        deploy.mockReset()
        deploy.mockResolvedValue({ payload: { projectName: 'sample', items: [] } } as never)
        const wrapper = mountDeploy(target)
        try {
            const portal = wrapper.vm.portal
            const compose = wrapper.get('textarea[aria-label="compose.yml"]')
            const deployButtons = wrapper.findAll<HTMLButtonElement>('.page-toolbar button[aria-busy]')
            expect(deployButtons).toHaveLength(2)
            expect(wrapper.find('.page-toolbar [role="status"]').exists()).toBe(false)
            expect(deployButtons.every(button => !button.element.disabled)).toBe(true)

            const submit = async (content: string) => {
                await compose.setValue(content)
                await deployButtons[0].trigger('click')
                await flushPromises()
                return portal.notifications[portal.notifications.length - 1]
            }

            expect(await submit('')).toMatchObject({ type: 'warning', message: '请先填写 compose.yml' })
            expect(await submit('version: "3.8"\nservices: {}')).toMatchObject({ type: 'error', message: expect.stringContaining('name: my-app') })
            expect(await submit('name: "  "\nservices: {}')).toMatchObject({ type: 'error', message: expect.stringContaining('name: my-app') })
            expect(await submit('name: sample\nservices: [}')).toMatchObject({ type: 'error', message: 'compose.yml 第 2 行附近有 YAML 语法错误' })
            expect(deploy).not.toHaveBeenCalled()

            await submit('name: sample\nservices: {}')
            expect(deploy).toHaveBeenCalledTimes(1)
        } finally {
            wrapper.unmount()
        }
    })

    it('rejects submit with permission and availability problems even when YAML is valid', async () => {
        vi.mocked(api.composeSwarmDeploy).mockReset()
        const wrapper = mountDeploy('swarm')
        try {
            await wrapper.get('textarea[aria-label="compose.yml"]').setValue('name: sample\nservices: {}')
            const button = wrapper.get<HTMLButtonElement>('.toolbar-desktop button[aria-busy]')
            const portal = wrapper.vm.portal
            const submit = async () => {
                await button.trigger('click')
                return portal.notifications[portal.notifications.length - 1]
            }

            portal.initialized = false
            expect(await submit()).toMatchObject({ type: 'warning', message: '正在加载部署权限…' })

            portal.initialized = true
            portal.serviceAvailability.swarm = false
            expect(await submit()).toMatchObject({ type: 'error', message: '当前部署目标不可用' })

            portal.serviceAvailability.swarm = true
            portal.permissions = ['POST /api/compose/docker']
            expect(await submit()).toMatchObject({ type: 'error', message: '当前账号没有部署权限' })
            expect(api.composeSwarmDeploy).not.toHaveBeenCalled()
        } finally {
            wrapper.unmount()
        }
    })

    it.each(['docker', 'swarm'] as const)('uses CSS to fill the available %s editor space', target => {
        const wrapper = mountDeploy(target)
        try {
            expect(wrapper.get('.editor-page').classes()).toContain('page')
            const body = wrapper.get('.editor-page > .card-body')
            expect(body.attributes('style')).toBeUndefined()
            expect(wrapper.vm).not.toHaveProperty('measureEditorHeight')
            expect(wrapper.vm).not.toHaveProperty('resizeObserver')
            expect(body.get('section').classes()).toEqual(expect.arrayContaining(['flex-1', 'min-h-min']))
            expect(body.get(':scope > div').classes()).toContain('shrink-0')
            const editors = wrapper.findAllComponents({ name: 'ComposeEditor' })
            expect(editors).toHaveLength(2)
            for (const editor of editors) {
                expect(editor.props('height')).toBe('100%')
                expect(editor.props('lineWrapping')).toBe(false)
            }
        } finally {
            wrapper.unmount()
        }
    })

    it.each(['docker', 'swarm'] as const)('keeps %s file drafts when changing tabs and deployment targets', async target => {
        const wrapper = mountDeploy(target)
        try {
            const tabs = wrapper.get('.tab-group')
            expect(tabs.classes()).toContain('lg:hidden')
            expect(tabs.get('button:first-child').attributes('aria-pressed')).toBe('true')
            const compose = wrapper.get('textarea[aria-label="compose.yml"]')
            const env = wrapper.get('textarea[aria-label=".env"]')
            await compose.setValue('name: sample\nservices: {}')
            await tabs.get('button:nth-child(2)').trigger('click')
            expect(tabs.get('button:nth-child(2)').attributes('aria-pressed')).toBe('true')
            expect(wrapper.vm.envTouched).toBe(false)
            await env.setValue('MODE=staging')
            await tabs.get('button:first-child').trigger('click')
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label="compose.yml"]').element.value).toBe('name: sample\nservices: {}')
            expect(wrapper.get<HTMLTextAreaElement>('textarea[aria-label=".env"]').element.value).toBe('MODE=staging')
            expect(wrapper.findAll('.editor-file')).toHaveLength(2)
            expect(env.element.closest('.hidden.lg\\:flex')).not.toBeNull()
            await env.trigger('focusin')
            expect(tabs.get('button:nth-child(2)').attributes('aria-pressed')).toBe('true')
            await wrapper.setProps({ target: target === 'docker' ? 'swarm' : 'docker' })
            expect(wrapper.vm.content).toBe('name: sample\nservices: {}')
            expect(wrapper.vm.envContent).toBe('MODE=staging')
            expect(wrapper.vm.envTouched).toBe(true)
            await wrapper.get('.toolbar-desktop button.btn-secondary').trigger('click')
            expect(wrapper.vm.content).toBe('')
            expect(wrapper.vm.envContent).toBe('')
            expect(wrapper.vm.envTouched).toBe(false)
            expect(wrapper.get('.tab-group button:first-child').attributes('aria-pressed')).toBe('true')
        } finally {
            wrapper.unmount()
        }
    })

    it.each(['docker', 'swarm'] as const)('uses shared %s guidance styling and highlights only storage risks', target => {
        const wrapper = mountDeploy(target)
        try {
            for (const help of wrapper.findAll('.editor-file .form-help')) {
                expect(help.classes().some(name => name.startsWith('text-amber-'))).toBe(false)
            }
            const risk = wrapper.find('.card-body > div > .form-help .text-amber-700')
            expect(risk.exists()).toBe(target === 'swarm')
            if (target === 'swarm') {
                expect(risk.text()).toContain('附加文件仅落盘到管理节点')
            }
        } finally {
            wrapper.unmount()
        }
    })

    it.each(['docker', 'swarm'] as const)('shows %s marketplace guidance below the active editor', async target => {
        const wrapper = mountDeploy(target)
        try {
            await wrapper.get('.tab-group button:nth-child(2)').trigger('click')
            wrapper.vm.onMarketplacePick({ name: 'redis', compose: 'services: {}', initURL: 'https://example.com/data.zip' })
            await wrapper.vm.$nextTick()
            expect(wrapper.vm.content).toBe('name: redis\nservices: {}')
            expect(wrapper.get('.tab-group button:first-child').attributes('aria-pressed')).toBe('true')
            const help = wrapper.get('.editor-file:first-child .form-help')
            expect(help.text()).toContain('已从应用市场预填模板')
            expect(help.classes().some(name => name.startsWith('text-amber-'))).toBe(false)
            const envHelp = wrapper.findAll('.editor-file')[1].get('.lg\\:hidden')
            expect(envHelp.text()).toBe(help.text())
            expect(envHelp.classes().some(name => name.startsWith('text-amber-'))).toBe(false)
            expect(wrapper.find('.card-body > .bg-amber-50').exists()).toBe(false)
            expect(wrapper.vm.initURL).toBe('https://example.com/data.zip')
        } finally {
            wrapper.unmount()
        }
    })

    it.each([
        ['123', '\uFEFF---\r\n'],
        ['true', '# Marketplace template\n--- # Project template\n'],
        ['null', ''],
        ['0x10', '---\r'],
    ])('prefills marketplace name %j as a YAML string', async (name, header) => {
        const deploy = vi.mocked(api.composeDockerDeploy).mockResolvedValueOnce({ success: true })
        const wrapper = mountDeploy('docker')
        const template = '# Service template\nservices:\n  app:\n    image: app:1 # Keep this comment\n'
            .replace(/\n/g, header.endsWith('\r') ? '\r' : '\n')
        try {
            wrapper.vm.onMarketplacePick({ name, compose: header + template })
            expect(load(wrapper.vm.content)).toMatchObject({ name, services: { app: { image: 'app:1' } } })
            expect(wrapper.vm.content.startsWith(header)).toBe(true)
            expect(wrapper.vm.content.endsWith(template)).toBe(true)
            await wrapper.get('.toolbar-desktop button[aria-busy]').trigger('click')
            expect(deploy).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ content: wrapper.vm.content, envContent: undefined }))
            const alreadyNamed = `name: existing-project\n${template}`
            wrapper.vm.onMarketplacePick({ name, compose: alreadyNamed })
            expect(wrapper.vm.content).toBe(alreadyNamed)
        } finally {
            wrapper.unmount()
        }
    })

    it('keeps the original marketplace template if a name cannot be inserted safely', () => {
        const wrapper = mountDeploy('docker')
        const compose = '# Flow mapping\n{services: {app: {image: app:1}}}\n'
        try {
            wrapper.vm.onMarketplacePick({ name: 'demo', compose })
            expect(wrapper.vm.content).toBe(compose)
        } finally {
            wrapper.unmount()
        }
    })

    it.each([
        { target: 'docker', editEnv: false },
        { target: 'docker', editEnv: true },
        { target: 'swarm', editEnv: false },
        { target: 'swarm', editEnv: true }
    ] as const)('preserves $target .env submission semantics with editEnv=$editEnv', async ({ target, editEnv }) => {
        const deploy = vi.mocked(target === 'docker' ? api.composeDockerDeploy : api.composeSwarmDeploy)
        let finish!: (result: Awaited<ReturnType<typeof deploy>>) => void
        deploy.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
        const wrapper = mountDeploy(target)
        try {
            await wrapper.get('textarea[aria-label="compose.yml"]').setValue('name: sample\nservices: {}')
            await wrapper.get('.tab-group button:nth-child(2)').trigger('click')
            if (editEnv) {
                await wrapper.get('textarea[aria-label=".env"]').setValue('MODE=staging')
                await wrapper.get('textarea[aria-label=".env"]').setValue('')
            }
            const confirm = wrapper.get<HTMLButtonElement>('.toolbar-desktop button[aria-busy]')
            expect(confirm.element.disabled).toBe(false)
            confirm.element.click()
            confirm.element.click()
            await flushPromises()
            expect(deploy).toHaveBeenCalledExactlyOnceWith({ content: 'name: sample\nservices: {}', envContent: editEnv ? '' : undefined, initURL: undefined, initFile: undefined })
            const busyConfirm = wrapper.get<HTMLButtonElement>('.toolbar-desktop button[aria-busy]')
            expect(busyConfirm.text()).toBe('部署')
            expect(busyConfirm.attributes('aria-busy')).toBe('true')
            expect(busyConfirm.find('.fa-spinner').exists()).toBe(true)
            expect(busyConfirm.element.disabled).toBe(true)
            expect(wrapper.get('section[aria-label="配置文件"]').attributes('aria-busy')).toBe('true')
            for (const tab of wrapper.findAll<HTMLButtonElement>('.tab-group button')) {
                expect(tab.element.disabled).toBe(true)
            }
            finish({ success: true, payload: { target, projectName: 'sample', items: [] } })
            await flushPromises()
            expect(wrapper.vm.$router.push).toHaveBeenCalledExactlyOnceWith(target === 'docker' ? '/docker/containers' : '/swarm/services')
        } finally {
            wrapper.unmount()
        }
    })

    it('holds a pick only for the matching target and session', () => {
        const selection = { name: 'redis', compose: 'services: {}' }
        pick.holdMarketplacePick(selection, 'docker', 7)
        expect(pick.takeMarketplacePick('swarm', 7)).toBeUndefined()
        expect(pick.takeMarketplacePick('docker', 8)).toBeUndefined()
        expect(pick.takeMarketplacePick('docker', 7)).toBe(selection)
        expect(pick.takeMarketplacePick('docker', 7)).toBeUndefined()

        const cancel = pick.holdMarketplacePick(selection, 'docker', 9)
        cancel()
        expect(pick.takeMarketplacePick('docker', 9)).toBeUndefined()
    })
})
