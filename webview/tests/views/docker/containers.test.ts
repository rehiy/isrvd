import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { expect, it, vi } from 'vitest'

import api from '@/service/api'
import Containers from '@/views/docker/containers.vue'

vi.mock('@/service/api', () => ({ default: { dockerContainerList: vi.fn() } }))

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
