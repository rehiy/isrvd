import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import Desktop from '@/views/remote/rdp.vue'

const fixture = vi.hoisted(() => ({ pending: null as Promise<void> | null }))
vi.mock('@/service/api', () => ({
    default: {
        remoteHostInspect: async () => {
            await fixture.pending
            return {
                payload: { addr: 'desktop.example.invalid:3389', protocol: 'rdp', certFingerprint: 'ab'.repeat(32) }
            }
        }
    }
}))

class Socket {
    static OPEN = 1
    readyState = 0
    binaryType = ''
    onopen: (() => void) | null = null
    onmessage: ((event: { data: ArrayBuffer }) => void) | null = null
    onclose: (() => void) | null = null
    send = vi.fn()
    close = vi.fn()
}

describe('RDP desktop', () => {
    const pinia = createPinia()

    it('allows cancelling before the desktop connects', async () => {
        const socket = new Socket()
        vi.stubGlobal('WebSocket', class { constructor() { return socket } })
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ clearRect: vi.fn() } as never)
        const wrapper = mount(Desktop, {
            global: { plugins: [pinia], mocks: { $route: { params: { id: 'fixture' } }, $t: (key: string) => key }, stubs: { RouterLink: true } }
        })
        try {
            await flushPromises()
            expect(wrapper.vm.busy).toBe(true)
            await wrapper.get('form button[type="button"]').trigger('click')
            expect(wrapper.vm.busy).toBe(false)
            expect(socket.onopen).toBeNull()
            expect(socket.close).toHaveBeenCalledOnce()
            expect(socket.send).not.toHaveBeenCalled()
        } finally {
            wrapper.unmount()
        }
    })

    it('does not connect after leaving while the host is loading', async () => {
        let finishLoading!: () => void
        fixture.pending = new Promise<void>(resolve => {
            finishLoading = resolve
        })
        const openSocket = vi.fn()
        vi.stubGlobal('WebSocket', class { constructor() { openSocket() } })
        const wrapper = mount(Desktop, {
            global: { plugins: [pinia], mocks: { $route: { params: { id: 'fixture' } }, $t: (key: string) => key } }
        })
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ clearRect: vi.fn() } as never)
        wrapper.unmount()
        fixture.pending = null
        finishLoading()
        await flushPromises()
        expect(openSocket).not.toHaveBeenCalled()
    })

    it('draws frames and clears session state', async () => {
        const socket = new Socket()
        const paint = vi.fn()
        const clear = vi.fn()
        vi.stubGlobal('WebSocket', class { constructor() { return socket } })
        vi.stubGlobal('ImageData', class {
            constructor(public data: Uint8ClampedArray, public width: number, public height: number) {}
        })
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ putImageData: paint, clearRect: clear } as never)
        const wrapper = mount(Desktop, {
            global: { plugins: [pinia], mocks: { $route: { params: { id: 'fixture' } }, $t: (key: string) => key }, stubs: { RouterLink: true } }
        })
        try {
            await flushPromises()
            expect(wrapper.vm.busy).toBe(true)
            socket.readyState = Socket.OPEN
            socket.onopen?.()
            expect(JSON.parse(socket.send.mock.calls[0][0])).toEqual({ width: 1280, height: 720 })
            const frame = new ArrayBuffer(12)
            const header = new DataView(frame)
            header.setUint16(0, 10, true)
            header.setUint16(2, 20, true)
            header.setUint16(4, 1, true)
            header.setUint16(6, 1, true)
            new Uint8Array(frame, 8).set([255, 0, 0, 255])
            socket.onmessage?.({ data: frame })
            await flushPromises()
            expect(paint).toHaveBeenCalledWith(expect.objectContaining({ width: 1, height: 1 }), 10, 20)
            expect(wrapper.find('form').exists()).toBe(false)

            // 无效画面数据应结束会话，避免留下不可操作的桌面。
            socket.onmessage?.({ data: frame.slice(0, 8) })
            await flushPromises()
            expect(wrapper.get('[role="alert"]').text()).toBe('远程桌面连接失败')
            expect(wrapper.vm.busy).toBe(false)
            expect(clear).toHaveBeenCalledWith(0, 0, 1280, 720)
            expect(socket.close).toHaveBeenCalledOnce()
        } finally {
            wrapper.unmount()
        }
    })
})
