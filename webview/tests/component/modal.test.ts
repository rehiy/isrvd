import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import BaseModal from '@/component/modal.vue'

function mountModal() {
    return mount(BaseModal, {
        props: { modelValue: false, title: '弹窗' },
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
    it('stacks a nested dialog above the dialog that opened it', async () => {
        const editor = mountModal()
        const confirm = mountModal()
        try {
            await editor.setProps({ modelValue: true })
            expect(layerOf(editor)).toBe(50)
            await confirm.setProps({ modelValue: true })
            expect(layerOf(confirm)).toBe(51)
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
            expect(layerOf(secondConfirm)).toBe(51)
            expect(layerOf(secondConfirm)).toBeGreaterThan(layerOf(editor))

            await editor.setProps({ modelValue: false })
            await next.setProps({ modelValue: true })
            expect(layerOf(next)).toBe(51)
            expect(layerOf(next)).toBe(layerOf(secondConfirm))
        } finally {
            next.unmount()
            secondConfirm.unmount()
            firstConfirm.unmount()
            editor.unmount()
        }
    })

    it('keeps a reopened dialog above an unrelated open dialog', async () => {
        const editor = mountModal()
        const confirm = mountModal()
        try {
            await editor.setProps({ modelValue: true })
            await confirm.setProps({ modelValue: true })
            expect(layerOf(confirm)).toBe(51)
            await confirm.setProps({ modelValue: false })
            await confirm.setProps({ modelValue: true })
            expect(layerOf(confirm)).toBe(51)
            expect(layerOf(confirm)).toBeGreaterThan(layerOf(editor))
        } finally {
            confirm.unmount()
            editor.unmount()
        }
    })
})
