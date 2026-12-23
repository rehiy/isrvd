import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { SwarmServiceDetail, SwarmTask } from '@/service/types'
import Nodes from '@/views/swarm/nodes.vue'
import Service from '@/views/swarm/service.vue'

vi.mock('@/service/api', () => ({
    default: {
        swarmNodeList: vi.fn().mockResolvedValue({ success: true, payload: [] }),
        swarmJoinToken: vi.fn().mockResolvedValue({ success: true, payload: { worker: 'worker-token', manager: 'manager-token' } }),
        swarmTaskList: vi.fn().mockResolvedValue({}),
        swarmServiceInspect: vi.fn().mockResolvedValue({})
    }
}))

describe('views/swarm', () => {
    it.each(['available', 'unavailable', 'denied'] as const)('shows both commands without tabs and copies them with the Clipboard API %s', async (clipboardStatus) => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const writeText = vi.fn().mockResolvedValue(undefined)
        if (clipboardStatus === 'denied') {
            writeText.mockRejectedValue(new DOMException('Clipboard permission denied', 'NotAllowedError'))
        }
        vi.stubGlobal('navigator', { languages: ['en'], clipboard: clipboardStatus === 'unavailable' ? undefined : { writeText } })
        const selections: Array<{ command: string; inDialog: boolean; readOnly: boolean; text: string }> = []
        const execCommand = vi.fn((command: string) => {
            const active = document.activeElement
            if (!(active instanceof HTMLTextAreaElement)) {
                return false
            }
            selections.push({
                command,
                inDialog: Boolean(active.closest('[role="dialog"]')),
                readOnly: active.readOnly,
                text: active.value.slice(active.selectionStart, active.selectionEnd),
            })
            return true
        })
        const originalExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand')
        Object.defineProperty(document, 'execCommand', { configurable: true, value: execCommand })
        const wrapper = mount(Nodes, {
            attachTo: document.body,
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string, value = '') => key.replace('{0}', value) },
                stubs: { RouterLink: true, Teleport: true },
            },
        })
        try {
            await wrapper.get('button[title="加入集群"]').trigger('click')
            await flushPromises()
            const dialog = wrapper.get('[role="dialog"]')
            const address = dialog.get<HTMLInputElement>('input[required]')
            const worker = dialog.get('section[aria-labelledby="swarm-join-worker"]')
            const manager = dialog.get('section[aria-labelledby="swarm-join-manager"]')
            const workerCopy = worker.get<HTMLButtonElement>('h2 + button')
            const managerCopy = manager.get<HTMLButtonElement>('h2 + button')
            expect(dialog.text()).not.toContain('节点角色')
            expect(dialog.findAll('[role="tablist"], [role="tab"], [role="tabpanel"]')).toHaveLength(0)
            expect(worker.isVisible()).toBe(true)
            expect(manager.isVisible()).toBe(true)
            expect(dialog.findAll('h2').map(heading => heading.text())).toEqual(['Worker 加入命令', 'Manager 加入命令'])
            for (const value of ['', '   ']) {
                await address.setValue(value)
                expect(worker.get('pre').text()).toBe('docker swarm join --token worker-token <manager-addr>:2377')
                expect(manager.get('pre').text()).toBe('docker swarm join --token manager-token <manager-addr>:2377')
                expect(dialog.findAll('pre strong.text-amber-300.underline')).toHaveLength(2)
                expect(workerCopy.element.disabled).toBe(true)
                expect(managerCopy.element.disabled).toBe(true)
            }
            await workerCopy.trigger('click')
            await managerCopy.trigger('click')
            expect(writeText).not.toHaveBeenCalled()
            expect(execCommand).not.toHaveBeenCalled()

            await address.setValue(' 192.0.2.10:2377 ')
            const workerCommand = 'docker swarm join --token worker-token 192.0.2.10:2377'
            const managerCommand = 'docker swarm join --token manager-token 192.0.2.10:2377'
            expect(worker.get('pre').text()).toBe(workerCommand)
            expect(manager.get('pre').text()).toBe(managerCommand)
            expect(dialog.findAll('pre strong')).toHaveLength(0)
            expect(workerCopy.element.disabled).toBe(false)
            expect(managerCopy.element.disabled).toBe(false)
            await workerCopy.trigger('click')
            await flushPromises()
            expect(workerCopy.attributes('title')).toBe('已复制')
            expect(workerCopy.attributes('data-success')).toBe('')
            expect(managerCopy.attributes('title')).toBe('复制命令')
            expect(managerCopy.attributes('data-success')).toBeUndefined()
            address.element.focus()
            expect(document.activeElement).toBe(address.element)
            await managerCopy.trigger('click')
            await flushPromises()
            expect(managerCopy.attributes('title')).toBe('已复制')
            const commands = [workerCommand, managerCommand]
            expect(writeText.mock.calls).toEqual(clipboardStatus === 'unavailable' ? [] : commands.map(text => [text]))
            expect(selections).toEqual(clipboardStatus === 'available' ? [] : commands.map(text => ({ command: 'copy', inDialog: true, readOnly: true, text })))
            expect(dialog.find('textarea').exists()).toBe(false)
            expect(document.activeElement).toBe(address.element)
        } finally {
            wrapper.unmount()
            if (originalExecCommand) {
                Object.defineProperty(document, 'execCommand', originalExecCommand)
            } else {
                Reflect.deleteProperty(document, 'execCommand')
            }
            vi.unstubAllGlobals()
        }
    })

    it('re-enables both refresh buttons after a detail request timeout', async () => {
        const inspect = vi.mocked(api.swarmServiceInspect)
        const wrapper = mount(Service, {
            global: {
                plugins: [createPinia()],
                mocks: { $t: (key: string) => key, $route: { params: { id: 'test-service' } } }
            }
        })
        try {
            await flushPromises()
            let reject!: (error: Error) => void
            inspect.mockClear().mockReturnValueOnce(new Promise((_, fail) => { reject = fail }))
            const desktop = wrapper.get<HTMLButtonElement>('.toolbar-desktop button.btn-secondary')
            const mobile = wrapper.get<HTMLButtonElement>('button[title="刷新"]')
            await desktop.trigger('click')
            expect(inspect).toHaveBeenCalledExactlyOnceWith('test-service')
            expect(desktop.element.disabled && mobile.element.disabled).toBe(true)
            expect(desktop.text()).toBe('刷新')
            reject(new Error('timeout'))
            await flushPromises()
            expect(desktop.element.disabled || mobile.element.disabled).toBe(false)
            await mobile.trigger('click')
            expect(inspect).toHaveBeenCalledTimes(2)
            await flushPromises()
        } finally {
            wrapper.unmount()
        }
    })

    it('shows the translated update state and preserves the Docker message', async () => {
        const detail: SwarmServiceDetail = {
            id: 'test-service', name: 'nginx', image: 'nginx', runningTasks: 1, createdAt: '', updatedAt: '',
            updateState: 'rollback_paused', updateMessage: 'Waiting for a healthy task',
        }
        vi.mocked(api.swarmServiceInspect).mockResolvedValueOnce({ success: true, payload: detail })
        const wrapper = mount(Service, {
            global: {
                plugins: [createPinia()],
                mocks: { $t: (key: string) => key === '回滚已暂停' ? 'Rollback paused' : key, $route: { params: { id: detail.id } } },
            },
        })
        try {
            await flushPromises()
            expect(wrapper.get('.detail-value.text-amber-600').text()).toBe('Rollback paused')
            expect(wrapper.text()).toContain(detail.updateMessage)
            expect(wrapper.text()).not.toContain('rollback_paused')
        } finally {
            wrapper.unmount()
        }
    })

    it('keeps the last matching detail and task snapshot when either refresh request fails', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
        const detail: SwarmServiceDetail = {
            id: 'test-service', name: 'previous-service', image: 'nginx', runningTasks: 1, createdAt: '', updatedAt: '',
        }
        const task: SwarmTask = {
            id: 'task', serviceID: detail.id, serviceName: detail.name, nodeID: 'node', nodeName: 'previous-node',
            slot: 1, image: 'nginx', state: 'running', message: '', err: '', updatedAt: '',
        }
        const inspect = vi.mocked(api.swarmServiceInspect).mockResolvedValueOnce({ success: true, payload: detail })
        const tasks = vi.mocked(api.swarmTaskList).mockResolvedValueOnce({ success: true, payload: [task] })
        const wrapper = mount(Service, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key, $route: { params: { id: detail.id } } } }
        })
        try {
            await flushPromises()
            expect(tasks).toHaveBeenCalledWith(detail.id)
            expect(wrapper.text()).toContain(task.nodeName)
            const refresh = wrapper.get('.toolbar-desktop button.btn-secondary')

            inspect.mockRejectedValueOnce(new Error('detail failed'))
            tasks.mockResolvedValueOnce({ success: true, payload: [{ ...task, nodeName: 'next-node' }] })
            await refresh.trigger('click')
            await flushPromises()
            expect(wrapper.text()).toContain(task.nodeName)
            expect(wrapper.text()).not.toContain('next-node')

            inspect.mockResolvedValueOnce({ success: true, payload: { ...detail, name: 'next-service' } })
            tasks.mockRejectedValueOnce(new Error('tasks failed'))
            await refresh.trigger('click')
            await flushPromises()
            expect(wrapper.text()).toContain(detail.name)
            expect(wrapper.text()).toContain(task.nodeName)
            expect(wrapper.text()).not.toContain('next-service')
        } finally {
            wrapper.unmount()
        }
    })
})
