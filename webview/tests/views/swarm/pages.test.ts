import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { SwarmServiceDetail, SwarmTask } from '@/service/types'
import Service from '@/views/swarm/service.vue'

vi.mock('@/service/api', () => ({
    default: {
        swarmTaskList: vi.fn().mockResolvedValue({}),
        swarmServiceInspect: vi.fn().mockResolvedValue({})
    }
}))

describe('views/swarm', () => {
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
