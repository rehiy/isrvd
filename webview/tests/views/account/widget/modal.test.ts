import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import api from '@/service/api'
import { RouteAccessPerm } from '@/service/types'
import MemberEditModal from '@/views/account/widget/member-edit-modal.vue'
import { expectVueComponent } from '../../../support/component'

vi.mock('@/service/api', () => ({ default: { accountRouteList: vi.fn() } }))

describe('views/account/widget', () => {
    it('exports the member edit modal', () => {
        expectVueComponent(MemberEditModal, 'member-edit-modal.vue')
    })

    it('toggles a permission group through its native checkbox without changing explicit grants', async () => {
        vi.mocked(api.accountRouteList).mockResolvedValue({ success: true, payload: [
            { key: 'GET /api/filer/list', module: 'filer', label: '列表', access: RouteAccessPerm },
            { key: 'GET /api/filer/file', module: 'filer', label: '文件', access: RouteAccessPerm },
            { key: 'POST /api/filer/file', module: 'filer', label: '写入', access: RouteAccessPerm, explicitGrant: true },
            { key: 'POST /api/cron/job', module: 'cron', label: '计划任务操作', access: RouteAccessPerm, explicitGrant: true },
        ] })
        const wrapper = mount(MemberEditModal, {
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await wrapper.vm.show()
            const group = wrapper.get<HTMLInputElement>('input[aria-label="文件管理"]')
            const rows = wrapper.findAll<HTMLInputElement>('.divide-y input')
            expect(group.element.tabIndex).toBe(0)
            expect(wrapper.get<HTMLInputElement>('input[aria-label="计划任务"]').element.disabled).toBe(true)
            await rows[0].setValue(true)
            expect(group.element.indeterminate).toBe(true)
            await group.setValue(true)
            expect(group.element.indeterminate).toBe(false)
            expect(rows.map(row => row.element.checked)).toEqual([true, true, false, false])
            await rows[2].setValue(true)
            await group.setValue(false)
            expect(rows.map(row => row.element.checked)).toEqual([false, false, true, false])
        } finally {
            wrapper.unmount()
        }
    })
})
