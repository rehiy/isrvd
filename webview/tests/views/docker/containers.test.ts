import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import Containers from '@/views/docker/containers.vue'

vi.mock('@/service/api', () => ({ default: { dockerContainerList: vi.fn(), dockerContainerAction: vi.fn() } }))

it('keeps the latest filter, retains rows during refresh and cancels on unmount', async () => {
    const running = { id: 'first', name: 'first', image: 'demo', state: 'running', status: '', ports: [], created: 1700000000 }
    const stopped = { ...running, id: 'second', name: 'second', state: 'exited' }
    const pending: (() => void)[] = []
    const list = vi.mocked(api.dockerContainerList).mockImplementation(all => new Promise(resolve => {
        pending.push(() => resolve({ success: true, payload: all ? [running, stopped] : [running] }))
    }))
    const wrapper = mount(Containers, {
        global: {
            plugins: [createPinia()],
            mocks: { $t: (key: string) => key },
            stubs: { RouterLink: true, PageSearch: true, ContainerCreateModal: true, ContainerEditModal: true },
        }
    })
    await wrapper.findAll('.tab-btn')[1].trigger('click')
    expect(list.mock.calls[0][2]?.aborted).toBe(true)
    pending[1]()
    await flushPromises()
    pending[0]()
    await flushPromises()
    expect(wrapper.vm.showAll).toBe(true)
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)

    const table = wrapper.get('table').element
    const refresh = wrapper.vm.loadContainers()
    await wrapper.vm.$nextTick()
    expect(wrapper.get('table').element).toBe(table)
    expect(wrapper.vm.loading).toBe(true)
    pending[2]()
    await refresh

    list.mockRejectedValueOnce(new Error('unavailable'))
    wrapper.vm.showAll = false
    await expect(wrapper.vm.loadContainers()).rejects.toThrow('unavailable')
    expect(wrapper.vm.showAll).toBe(true)
    expect(wrapper.vm.loading).toBe(false)

    const last = wrapper.vm.loadContainers()
    wrapper.unmount()
    expect(list.mock.calls[4][2]?.aborted).toBe(true)
    pending[3]()
    await last
})

it.each(['.table-actions', '.card-actions'])('resumes once while the list refreshes from %s', async layout => {
    const pinia = createPinia()
    const portal = usePortal(pinia)
    portal.founder = true
    portal.serviceAvailability.docker = true
    const paused = { id: 'paused', name: 'paused', image: 'demo', state: 'paused', status: '', ports: [], created: 1700000000 }
    const pending: (() => void)[] = []
    vi.mocked(api.dockerContainerList).mockReset()
        .mockResolvedValueOnce({ success: true, payload: [paused] })
        .mockImplementationOnce(() => new Promise(resolve => {
            pending.push(() => resolve({ success: true, payload: [{ ...paused, state: 'running' }] }))
        }))
    const action = vi.mocked(api.dockerContainerAction).mockReset().mockResolvedValue({ success: true })
    const wrapper = mount(Containers, {
        global: {
            plugins: [pinia],
            mocks: { $t: (key: string) => key },
            stubs: { RouterLink: true, PageSearch: true, ContainerCreateModal: true, ContainerEditModal: true },
        }
    })
    try {
        await flushPromises()
        const selector = `${layout} button[title="恢复"]`
        const resume = wrapper.get<HTMLButtonElement>(selector)
        expect(resume.classes()).toContain('btn-icon-emerald')
        expect(wrapper.find(`${layout} button[title="启动"]`).exists()).toBe(false)
        await resume.trigger('click')
        expect(portal.confirm.title).toBe('恢复容器')
        expect(portal.confirm.iconColor).toBe('emerald')
        await portal.handleConfirm()
        expect(portal.confirm.show).toBe(false)
        expect(resume.element.disabled).toBe(true)
        await resume.trigger('click')
        expect(portal.confirm.show).toBe(false)
        expect(action.mock.calls).toEqual([['paused', 'unpause']])

        pending[0]()
        await flushPromises()
        expect(wrapper.find(selector).exists()).toBe(false)
    } finally {
        wrapper.unmount()
    }
})
