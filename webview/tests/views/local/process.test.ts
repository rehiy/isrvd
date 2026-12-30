import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'
import api from '@/service/api'
import ConfirmModal from '@/component/confirm.vue'
import ProcessPage from '@/views/local/process.vue'

vi.mock('@/service/api', () => ({ default: { localProcessList: vi.fn() } }))

const parent = {
    name: 'parent', pid: 1, ppid: 0, username: 'root', status: 'running',
    cpuMillis: 0, memoryRss: 4096, memoryPercent: 1, createTime: 1700000000000,
}

it('mounts only the active process layout and keeps filtering across the breakpoint', async () => {
    const media = { matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }
    vi.stubGlobal('matchMedia', () => media)
    const pinia = createPinia()
    vi.spyOn(usePortal(pinia), 'hasPerm').mockReturnValue(true)
    const processes = [parent, { ...parent, pid: 2, ppid: 1, name: 'child' }]
    vi.mocked(api.localProcessList).mockResolvedValue({ success: true, payload: { processes } })
    const wrapper = mount(ProcessPage, {
        global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { PageSearch: true } },
    })
    try {
        await flushPromises()
        expect(wrapper.findAll('tbody tr')).toHaveLength(2)
        expect(wrapper.find('.card-list-mobile').exists()).toBe(false)
        const format = vi.spyOn(wrapper.vm, 'formatStartTime')
        await wrapper.vm.loadProcesses()
        await wrapper.vm.$nextTick()
        expect(format.mock.calls.length).toBeLessThanOrEqual(2)
        wrapper.vm.searchText = 'child'
        const change = media.addEventListener.mock.calls[0][1]
        change({ matches: false })
        await wrapper.vm.$nextTick()
        expect(wrapper.find('table').exists()).toBe(false)
        expect(wrapper.findAll('.card-interactive')).toHaveLength(1)
        wrapper.vm.showParentTree = true
        await wrapper.vm.$nextTick()
        expect(wrapper.findAll('.card-interactive')).toHaveLength(2)
        change({ matches: true })
        await wrapper.vm.$nextTick()
        expect(wrapper.findAll('tbody tr')).toHaveLength(2)
        expect(wrapper.get('tbody').text()).toContain('PPID 1')
    } finally {
        wrapper.unmount()
        expect(media.removeEventListener).toHaveBeenCalledWith('change', media.addEventListener.mock.calls[0][1])
    }
})

it('warns before either process termination and closes the confirmation once on cancel', async () => {
    const pinia = createPinia()
    const portal = usePortal(pinia)
    vi.spyOn(portal, 'hasPerm').mockReturnValue(true)
    const closeConfirm = vi.spyOn(portal, 'closeConfirm')
    vi.mocked(api.localProcessList).mockResolvedValue({ success: true, payload: { processes: [parent] } })
    const global = { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { PageSearch: true, Teleport: true } }
    const page = mount(ProcessPage, { global })
    const confirm = mount(ConfirmModal, { global })
    try {
        await flushPromises()
        for (const [force, confirmClass] of [[false, 'btn-amber'], [true, 'btn-danger']] as const) {
            page.vm.openKill(parent, force)
            await flushPromises()
            const note = confirm.get('.modal-footer-note')
            expect(note.text()).toContain('此操作不可恢复')
            expect(note.classes()).toContain('text-red-600')
            expect(note.findAll('i.fa-triangle-exclamation')).toHaveLength(1)
            expect(confirm.find(`button.${confirmClass}`).exists()).toBe(true)
        }
        await confirm.get('.modal-footer-actions .btn-secondary').trigger('click')
        expect(portal.confirm.show).toBe(false)
        expect(closeConfirm).toHaveBeenCalledOnce()
        expect(confirm.find('[role="dialog"]').exists()).toBe(false)
    } finally {
        confirm.unmount()
        page.unmount()
    }
})
