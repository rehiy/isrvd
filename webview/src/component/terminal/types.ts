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
        return this.socket?.readyState === WebSocket.CONNECTING || this.socket?.readyState === WebSocket.OPEN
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

        // 旧连接的迟到事件不能写入新终端或清除新连接状态。
        term.onData(data => this.socket === socket && socket.readyState === WebSocket.OPEN && socket.send(data))
        term.onResize(() => this.socket === socket && this.sendResize())
        socket.onopen = () => {
            if (this.socket !== socket) {
                return
            }
            this.term?.write(useLocaleStore().t('[连接中...]') + '\r\n')
            this.sendResize(true)
        }
        socket.onmessage = e => {
            if (this.socket === socket) {
                this.term?.write(e.data)
            }
        }
        socket.onclose = () => {
            if (this.socket !== socket) {
                return
            }
            this.socket = null
            this.lastCols = 0
            this.lastRows = 0
            this.term?.write('\r\n' + useLocaleStore().t('[连接已关闭]') + '\r\n')
        }
        socket.onerror = (e: Event) => {
            if (this.socket === socket) {
                this.term?.write(`\r\n${useLocaleStore().t('[连接错误: {0}]', (e as ErrorEvent).message ?? '')}\r\n`)
            }
        }

        term.focus()
    }

    disconnect(): void {
        if (!this.term && !this.socket) {
            return
        }  // 幂等保护
        const socket = this.socket
        this.socket = null
        this.lastCols = 0
        this.lastRows = 0
        const term = this.term
        this.term = null
        this.fitAddon = null
        socket?.close()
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
