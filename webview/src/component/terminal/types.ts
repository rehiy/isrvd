import { Terminal } from '@xterm/xterm'

import { useLocaleStore } from '@/stores'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'

/**
 * 终端适配器接口
 */
export interface TerminalAdapter {
    readonly connected: boolean
    /** 连接处于打开状态，关闭页面会中断会话 */
    readonly active: boolean
    connect(el: HTMLElement): void
    disconnect(): void
    fit(): void
}

/**
 * 基于 WebSocket 的通用终端实现，传入 wsUrl 即可。
 */
export class WsTerminal implements TerminalAdapter {
    private term: Terminal | null = null
    private socket: WebSocket | null = null
    private fitAddon: FitAddon | null = null
    private lastCols = 0
    private lastRows = 0

    get connected(): boolean {
        return this.socket !== null
    }

    get active(): boolean {
        return this.socket?.readyState === WebSocket.OPEN
    }

    constructor(private wsUrl: string) {}

    connect(el: HTMLElement): void {
        if (!el) {
            return
        }
        this.disconnect()

        const fitAddon = new FitAddon()
        const term = new Terminal({
            fontSize: 15,
            cursorBlink: true,
            theme: { background: '#0f172a' }
        })
        const uaPlatform = (navigator as Navigator & { userAgentData?: { platform?: string } }).userAgentData?.platform || navigator.userAgent
        const isMac = /Mac|iPhone|iPad|iPod/.test(uaPlatform)
        term.attachCustomKeyEventHandler(event => {
            if (isMac || !event.ctrlKey || event.altKey || event.metaKey || event.isComposing) {
                return true
            }

            const key = event.key.toLowerCase()
            // 仅跳过 xterm 按键处理，不阻止浏览器触发原生 copy/paste 事件。
            // Ctrl+V 与 Ctrl+Shift+V 都交给浏览器粘贴，避免 xterm 同时发送 ^V。
            if (key === 'v') {
                return false
            }
            // 无选区时保留 Ctrl+C 的中断语义；复制后保留选区，避免长按误中断。
            if (key === 'c' && !event.shiftKey && term.hasSelection()) {
                return false
            }
            return true
        })
        term.loadAddon(fitAddon)
        term.open(el)
        fitAddon.fit()

        this.fitAddon = fitAddon
        this.term = term

        const socket = new WebSocket(this.wsUrl)
        this.socket = socket

        // 所有回调都通过 this.term 访问，disconnect 后 this.term 为 null，回调自动失效
        term.onData(data => socket.readyState === WebSocket.OPEN && socket.send(data))
        term.onResize(() => this.sendResize())
        socket.onopen = () => {
            this.term?.write(useLocaleStore().t('[连接中...]') + '\r\n')
            this.sendResize(true)
        }
        socket.onmessage = e => this.term?.write(e.data)
        socket.onclose = () => this.term?.write('\r\n' + useLocaleStore().t('[连接已关闭]') + '\r\n')
        socket.onerror = (e: Event) => this.term?.write(`\r\n${useLocaleStore().t('[连接错误: {0}]', (e as ErrorEvent).message ?? '')}\r\n`)

        term.focus()
    }

    disconnect(): void {
        if (!this.term && !this.socket) {
            return
        }  // 幂等保护
        this.socket?.close()
        this.socket = null
        this.lastCols = 0
        this.lastRows = 0
        // 先清空 this.term，socket 的 onclose 回调通过 this.term?.write 访问，此后回调自动失效
        const term = this.term
        this.term = null
        this.fitAddon = null
        term?.dispose()
    }

    fit(): void {
        if (!this.term || !this.fitAddon) {
            return
        }
        this.fitAddon.fit()
        this.sendResize()
    }

    private sendResize(force = false): void {
        if (!this.term || !this.socket || this.socket.readyState !== WebSocket.OPEN) {
            return
        }
        const cols = this.term.cols
        const rows = this.term.rows
        if (!force && cols === this.lastCols && rows === this.lastRows) {
            return
        }
        this.lastCols = cols
        this.lastRows = rows
        this.socket.send(`\u0000isrvd:resize:${cols}:${rows}`)
    }
}
