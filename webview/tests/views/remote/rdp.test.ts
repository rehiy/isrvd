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
                payload: { addr: 'desktop.example.invalid:3389', protocol: 'rdp' }
            }
        }
    }
}))

class Socket {
    static OPEN = 1
    readyState = 0
    binaryType = ''
    onopen: (() => void) | null = null
    onmessage: ((event: { data: ArrayBuffer | string }) => void) | null = null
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

    it.each([
        { trust: 'once', label: '仅信任本次', previousFingerprint: undefined },
        { trust: 'remember', label: '记住此证书', previousFingerprint: '01'.repeat(32) },
    ])('shows the certificate and sends the $trust decision', async ({ trust, label, previousFingerprint }) => {
        const socket = new Socket()
        vi.stubGlobal('WebSocket', class extends Socket { constructor() { super(); return socket } })
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ clearRect: vi.fn() } as never)
        const wrapper = mount(Desktop, {
            global: {
                plugins: [pinia], mocks: { $route: { params: { id: 'fixture' } }, $t: (key: string) => key },
                stubs: { RouterLink: true, Teleport: true },
            },
        })
        try {
            await flushPromises()
            socket.readyState = Socket.OPEN
            socket.onopen?.()
            const fingerprint = 'ab'.repeat(32)
            socket.onmessage?.({ data: JSON.stringify({ type: 'certificate', address: 'desktop.example.invalid:3389', fingerprint, previousFingerprint }) })
            await flushPromises()
            const dialog = wrapper.get('[role="dialog"]')
            expect(dialog.attributes('aria-label')).toBe(previousFingerprint ? 'RDP 证书已变更' : '确认 RDP 证书')
            expect(dialog.text()).toContain(fingerprint)
            if (previousFingerprint) {
                expect(dialog.text()).toContain(previousFingerprint)
            }
            expect(socket.send).toHaveBeenCalledTimes(1)
            const button = dialog.findAll('button').find(candidate => candidate.text() === label)
            expect(button).toBeDefined()
            await button?.trigger('click')
            expect(JSON.parse(socket.send.mock.calls[1][0])).toEqual({ type: 'certificate', fingerprint, trust })
            expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
        } finally {
            wrapper.unmount()
        }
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

    it('switches resolution from the toolbar and reconnects', async () => {
        const sockets: Socket[] = []
        vi.stubGlobal('WebSocket', class {
            constructor() {
                const socket = new Socket()
                sockets.push(socket)
                return socket
            }
        })
        vi.stubGlobal('ImageData', class {
            constructor(public data: Uint8ClampedArray, public width: number, public height: number) {}
        })
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ putImageData: vi.fn(), clearRect: vi.fn() } as never)
        const wrapper = mount(Desktop, {
            global: { plugins: [pinia], mocks: { $route: { params: { id: 'fixture' } }, $t: (key: string) => key }, stubs: { RouterLink: true } }
        })
        try {
            await flushPromises()
            expect(wrapper.find('form select').exists()).toBe(false)
            const first = sockets[0]
            first.readyState = Socket.OPEN
            first.onopen?.()
            expect(JSON.parse(first.send.mock.calls[0][0])).toEqual({ width: 1280, height: 720 })
            const frame = new ArrayBuffer(12)
            const header = new DataView(frame)
            header.setUint16(4, 1, true)
            header.setUint16(6, 1, true)
            first.onmessage?.({ data: frame })
            await flushPromises()
            const select = wrapper.get('select[aria-label="分辨率"]')
            expect((select.element as HTMLSelectElement).value).toBe('1280x720')

            await select.setValue('1600x900')
            expect(first.close).toHaveBeenCalledOnce()
            expect(sockets).toHaveLength(2)
            sockets[1].readyState = Socket.OPEN
            sockets[1].onopen?.()
            expect(JSON.parse(sockets[1].send.mock.calls[0][0])).toEqual({ width: 1600, height: 900 })
        } finally {
            wrapper.unmount()
        }
    })
})
