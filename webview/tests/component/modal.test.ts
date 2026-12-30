import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { h } from 'vue'

import Dropdown from '@/component/dropdown.vue'
import BaseModal from '@/component/modal.vue'

function mountModal(slots?: { 'footer-note': string }) {
    return mount(BaseModal, {
        props: { modelValue: false, title: '弹窗' },
        slots,
        global: {
            mocks: { $t: (key: string) => key },
            stubs: { Teleport: true }
        }
    })
}

function layerOf(wrapper: ReturnType<typeof mountModal>) {
    return Number(wrapper.get<HTMLElement>('.modal-backdrop').element.style.getPropertyValue('--modal-layer'))
}

describe('component/modal', () => {
    it('renders notes before the actions and labels the sole footer action Cancel', async () => {
        const modal = mountModal({ 'footer-note': '注意事项' })
        try {
            await modal.setProps({ modelValue: true, showConfirm: false })
            const footer = modal.get('.modal-footer')
            const note = footer.get('.modal-footer-note')
            expect(note.text()).toBe('注意事项')
            expect(note.get('i.fa-circle-info').attributes('aria-hidden')).toBe('true')
            expect(note.attributes('tabindex')).toBeUndefined()
            expect(note.element.nextElementSibling).toBe(footer.get('.modal-footer-actions').element)
            const actions = footer.findAll('button')
            expect(actions).toHaveLength(1)
            expect(actions[0].text()).toBe('取消')
            expect(modal.get('button[aria-label="关闭"]').find('.fa-times').exists()).toBe(true)
            expect(modal.find('button[aria-label="刷新"]').exists()).toBe(false)
            await actions[0].trigger('click')
            expect(modal.emitted('cancel')).toEqual([[]])
            expect(modal.emitted('update:modelValue')).toEqual([[false]])
        } finally {
            modal.unmount()
        }
    })

    it.each([['warning', 'text-amber-700'], ['danger', 'text-red-600']] as const)('renders a warning icon for the %s note', async (footerNoteTone, color) => {
        const modal = mountModal({ 'footer-note': '<p>操作风险</p>' })
        try {
            await modal.setProps({ modelValue: true, footerNoteTone })
            const note = modal.get('.modal-footer-note')
            expect(note.classes()).toContain(color)
            expect(note.findAll('i')).toHaveLength(1)
            expect(note.get('i.fa-triangle-exclamation').attributes('aria-hidden')).toBe('true')
        } finally {
            modal.unmount()
        }
    })

    it('fits long titles and subtitles within the shared header layout', async () => {
        const modal = mountModal()
        const title = '很长的标题'.repeat(20)
        const subtitle = 'POST /api/' + 'segment/'.repeat(20)
        try {
            await modal.setProps({ modelValue: true, title })
            const header = modal.get('header')
            expect(header.classes()).toEqual(expect.arrayContaining(['min-h-16', 'items-center', 'shrink-0']))
            expect(header.get('h1').classes()).toContain('line-clamp-2')
            expect(header.get('h1').attributes('title')).toBe(title)

            await modal.setProps({ subtitle })
            expect(modal.get('header h1').classes()).not.toContain('line-clamp-2')
            expect(modal.get('header .item-subtitle').attributes('title')).toBe(subtitle)
            expect(modal.find('header button[aria-label="关闭"]').exists()).toBe(true)
        } finally {
            modal.unmount()
        }
    })

    it('shares the header icon style and allows closing during a read-only refresh', async () => {
        const modal = mountModal()
        try {
            await modal.setProps({ modelValue: true, showRefresh: true })
            const refresh = () => modal.get<HTMLButtonElement>('button[aria-label="刷新"]')
            const close = () => modal.get<HTMLButtonElement>('button[aria-label="关闭"]')
            expect(refresh().classes()).toEqual(close().classes())
            expect(refresh().get('i').classes()).toContain('text-sm')
            expect(close().get('i').classes()).toContain('text-sm')
            expect(refresh().attributes('title')).toBe('刷新')
            expect(close().attributes('title')).toBe('关闭')
            await refresh().trigger('click')
            expect(modal.emitted('refresh')).toEqual([[]])

            await modal.setProps({ confirmLoading: true })
            expect(refresh().element.disabled).toBe(true)
            expect(close().element.disabled).toBe(true)

            await modal.setProps({ confirmLoading: false, refreshLoading: true })
            expect(refresh().element.disabled).toBe(true)
            expect(refresh().attributes('aria-busy')).toBe('true')
            expect(refresh().find('.fa-spin').exists()).toBe(true)
            await refresh().trigger('click')
            expect(modal.emitted('refresh')).toEqual([[]])
            expect(close().element.disabled).toBe(false)
            await close().trigger('click')
            expect(modal.emitted('cancel')).toEqual([[]])
            expect(modal.emitted('update:modelValue')).toEqual([[false]])
        } finally {
            modal.unmount()
        }
    })

    it('stacks a nested dialog above the dialog that opened it', async () => {
        const editor = mountModal()
        const confirm = mountModal()
        try {
            await editor.setProps({ modelValue: true })
            expect(layerOf(editor)).toBe(0)
            await confirm.setProps({ modelValue: true })
            expect(layerOf(confirm)).toBe(1)
            expect(layerOf(confirm)).toBeGreaterThan(layerOf(editor))
        } finally {
            confirm.unmount()
            editor.unmount()
        }
    })

    it('reuses a released layer without dropping below a still-open dialog', async () => {
        const editor = mountModal()
        const firstConfirm = mountModal()
        const secondConfirm = mountModal()
        const next = mountModal()
        try {
            await editor.setProps({ modelValue: true })
            await firstConfirm.setProps({ modelValue: true })
            await firstConfirm.setProps({ modelValue: false })
            await secondConfirm.setProps({ modelValue: true })
            expect(layerOf(secondConfirm)).toBe(1)
            expect(layerOf(secondConfirm)).toBeGreaterThan(layerOf(editor))

            await editor.setProps({ modelValue: false })
            await next.setProps({ modelValue: true })
            expect(layerOf(next)).toBeGreaterThan(layerOf(secondConfirm))
        } finally {
            next.unmount()
            secondConfirm.unmount()
            firstConfirm.unmount()
            editor.unmount()
        }
    })

    it('places a teleported dropdown above its owning dialog', async () => {
        const modal = mount(BaseModal, {
            props: { modelValue: false },
            slots: { default: () => h(Dropdown, { open: true }, { default: () => '选项' }) },
            global: { mocks: { $t: (key: string) => key }, stubs: { Teleport: true } }
        })
        try {
            await modal.setProps({ modelValue: true })
            await flushPromises()
            const panel = modal.get<HTMLElement>('.dropdown-panel').element
            expect(panel.style.getPropertyValue('--dropdown-layer')).toBe(`calc(var(--layer-modal) + ${layerOf(modal)} * 2 + 1)`)
        } finally {
            modal.unmount()
        }
    })

    it('keeps a reopened dialog above an unrelated open dialog', async () => {
        const editor = mountModal()
        const confirm = mountModal()
        try {
            await editor.setProps({ modelValue: true })
            await confirm.setProps({ modelValue: true })
            expect(layerOf(confirm)).toBe(1)
            await confirm.setProps({ modelValue: false })
            await confirm.setProps({ modelValue: true })
            expect(layerOf(confirm)).toBe(1)
            expect(layerOf(confirm)).toBeGreaterThan(layerOf(editor))
        } finally {
            confirm.unmount()
            editor.unmount()
        }
    })
})
