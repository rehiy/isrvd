import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import type { IMarker } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'

import { useLocaleStore } from '@/stores/locale'

type CommandResult = { output: string; exitCode: number }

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
    /** 当前连接或已发送的终端输入变化时递增。 */
    readonly inputRevision: number
    /** 提交一条命令，只观察随后收到的回显，不确认命令是否结束。 */
    executeCommandAndObserve(command: string, signal: AbortSignal): Promise<string | undefined> | undefined
    readonly tracksCommands: boolean
    executeCommandAndWait(command: string, signal: AbortSignal): Promise<CommandResult | undefined> | undefined
    /** 读取最近的可见回显；终端未就绪时返回 undefined。 */
    readOutput(): string | undefined
}

// 判断是否为可提交的单行命令，拒绝空白、超长和含控制字符的内容。
export function isTerminalCommand(command: unknown): command is string {
    return typeof command === 'string' && command.length <= 4096 && !!command.trim() && !/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u.test(command)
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
    private ready = false
    private revision = 0
    private cancelCommand?: () => void
    private shellProtocol?: number
    private promptProtocol?: number
    private promptReady = false
    private onShellMarker?: (data: string) => void
    private onSocketOutput?: () => void

    // 当前 Shell 是否支持命令边界标记，支持时才能获取退出码。
    get tracksCommands(): boolean {
        return this.shellProtocol !== undefined
    }

    // 输入版本号，用于判断命令发出后终端是否又有新输入。
    get inputRevision(): number {
        return this.revision
    }

    // 连接是否正在建立或已建立。
    get connected(): boolean {
        return this.socket?.readyState === WebSocket.CONNECTING || this.socket?.readyState === WebSocket.OPEN
    }

    // 连接是否已建立并可收发数据。
    get active(): boolean {
        return this.socket?.readyState === WebSocket.OPEN
    }

    constructor(private wsUrl: string, private readonly shellIntegration = false) {}

    // 监听 OSC 133 和 633 标记，识别 Shell 提示符与命令的开始、结束。
    private registerShellIntegration(term: Terminal): void {
        for (const protocol of [133, 633]) {
            term.parser.registerOscHandler(protocol, data => {
                if (this.shellProtocol !== undefined && protocol !== this.shellProtocol) {
                    return false
                }
                if (data === 'A') {
                    this.promptProtocol = protocol
                    this.promptReady = false
                } else if (data === 'B') {
                    if (this.promptProtocol !== protocol) {
                        return false
                    }
                    this.shellProtocol = protocol
                    this.promptProtocol = undefined
                    this.promptReady = true
                } else if (data === 'C' || data === 'D' || data.startsWith('D;')) {
                    this.promptProtocol = undefined
                    this.promptReady = false
                } else {
                    return false
                }
                this.onShellMarker?.(data)
                return false
            })
        }
    }

    // 创建终端并建立 WebSocket 连接，已有连接会先断开。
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
        if (this.shellIntegration) {
            this.registerShellIntegration(term)
        }
        term.loadAddon(fitAddon)
        term.open(el)
        fitAddon.fit()

        this.fitAddon = fitAddon
        this.term = term

        const socket = new WebSocket(this.wsUrl)
        this.socket = socket

        // 旧连接的迟到事件不能写入新终端或清除新连接状态。
        term.onData(data => {
            if (this.socket === socket && socket.readyState === WebSocket.OPEN) {
                this.revision++
                this.promptProtocol = undefined
                this.promptReady = false
                socket.send(data)
            }
        })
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
                this.ready = true
                this.term?.write(e.data)
                if (e.data.length) {
                    this.onSocketOutput?.()
                }
            }
        }
        socket.onclose = () => {
            if (this.socket !== socket) {
                return
            }
            this.cancelCommand?.()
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

    // 返回可接受命令的终端；未就绪、全屏程序运行中或已有命令执行时返回 undefined。
    private commandTerminal(command: string): Terminal | undefined {
        const term = this.term
        if (term && this.ready && this.active && !this.cancelCommand && !term.options.disableStdin
            && term.buffer.active.type === 'normal' && (!this.tracksCommands || this.promptReady) && isTerminalCommand(command)) {
            return term
        }
        return undefined
    }

    // 向终端写入命令并回车，支持括号粘贴模式时整体粘贴。
    private submitCommand(term: Terminal, line: string): void {
        const text = term.modes.bracketedPasteMode && !term.options.ignoreBracketedPasteMode ? `\x1b[200~${line}\x1b[201~` : line
        // 回车在括号粘贴序列之外，且与命令同批发送，避免其他输入插入。
        term.input(`${text}\r`)
    }

    // 两种收集方式共用同一段终端缓冲区和取消机制，但结束条件由各自决定。
    private beginCapture<T>(term: Terminal, signal: AbortSignal, timeout: number, resolve: (value?: T) => void, cleanup?: () => void) {
        let start: IMarker | undefined
        let startCol = 0
        const cancel = () => finish()
        const timer = setTimeout(cancel, timeout)
        const bufferChange = term.buffer.onBufferChange(cancel)
        const finish = (value?: T) => {
            if (this.cancelCommand !== cancel) {
                return
            }
            this.cancelCommand = undefined
            this.onSocketOutput = undefined
            this.onShellMarker = undefined
            clearTimeout(timer)
            signal.removeEventListener('abort', cancel)
            bufferChange.dispose()
            start?.dispose()
            cleanup?.()
            resolve(value)
        }
        this.cancelCommand = cancel
        signal.addEventListener('abort', cancel, { once: true })
        const mark = () => {
            if (this.cancelCommand === cancel) {
                start = term.registerMarker()
                startCol = term.buffer.active.cursorX
            }
        }
        const read = () => {
            const buffer = term.buffer.active
            const end = buffer.baseY + buffer.cursorY
            if (!start || start.line < 0 || end < start.line || (end === start.line && buffer.cursorX < startCol)) {
                return undefined
            }
            return this.readLines(term, start.line, end, startCol, buffer.cursorX)
        }
        return { mark, read, finish, cancel }
    }

    // 执行命令并在输出静默后返回内容，用于无法追踪退出码的 Shell。
    executeCommandAndObserve(command: string, signal: AbortSignal): Promise<string | undefined> | undefined {
        const term = this.commandTerminal(command)
        if (!term || signal.aborted) {
            return undefined
        }
        return new Promise(resolve => {
            let input: ReturnType<Terminal['onData']> | undefined
            let idle: ReturnType<typeof setTimeout> | undefined
            let frames = 0
            const capture = this.beginCapture<string>(term, signal, 15_000, resolve, () => {
                clearTimeout(idle)
                input?.dispose()
            })
            this.onSocketOutput = () => {
                const frame = ++frames
                clearTimeout(idle)
                idle = setTimeout(() => term.write('', () => {
                    if (this.cancelCommand === capture.cancel && frame === frames) {
                        capture.finish(capture.read() || undefined)
                    }
                }), 2_000)
            }
            // 已排队但尚未渲染的旧回显不能算入本次观察。
            term.write('', capture.mark)
            this.submitCommand(term, command)
            if (this.cancelCommand === capture.cancel) {
                input = term.onData(capture.cancel)
            }
        })
    }

    // 执行命令并等待结束标记，返回输出和退出码；期间出现其他输入则放弃。
    executeCommandAndWait(command: string, signal: AbortSignal): Promise<CommandResult | undefined> | undefined {
        const term = this.commandTerminal(command)
        if (!this.tracksCommands || !term || signal.aborted) {
            return undefined
        }
        this.promptReady = false
        return new Promise(resolve => {
            const capture = this.beginCapture<CommandResult>(term, signal, 120_000, resolve)
            let result: CommandResult | undefined
            let phase: 'submitted' | 'running' | 'finished' | 'prompt' = 'submitted'
            let revision = this.revision
            this.onShellMarker = data => {
                if (this.revision !== revision) {
                    capture.cancel()
                    return
                }
                if (data === 'C' && phase === 'submitted') {
                    phase = 'running'
                    capture.mark()
                } else if ((data === 'D' || data.startsWith('D;')) && phase === 'running') {
                    phase = 'finished'
                    const exitCode = /^D;\d{1,3}$/.test(data) ? Number(data.slice(2)) : undefined
                    if (exitCode !== undefined && exitCode <= 255) {
                        const output = capture.read()
                        if (output !== undefined) {
                            result = { output, exitCode }
                        }
                    }
                } else if (data === 'A') {
                    if (phase === 'finished') {
                        phase = 'prompt'
                    } else if (phase !== 'prompt') {
                        capture.cancel()
                    }
                } else if (data === 'B' && phase === 'prompt') {
                    capture.finish(result)
                } else if (data === 'C' || phase === 'prompt') {
                    capture.cancel()
                }
            }
            this.submitCommand(term, command)
            revision = this.revision
        })
    }

    // 读取终端光标之前的最近输出，终端不可用时返回 undefined。
    readOutput(): string | undefined {
        if (!this.term || !this.ready || !this.active) {
            return undefined
        }
        const buffer = this.term.buffer.active
        return this.readLines(this.term, 0, Math.min(buffer.length - 1, buffer.baseY + buffer.cursorY))
    }

    // 读取缓冲区指定范围末尾的文本，限制行数和长度并去除控制字符。
    private readLines(term: Terminal, start: number, end: number, startCol = 0, endCol?: number): string {
        const buffer = term.buffer.active
        const lines: string[] = []
        for (let index = Math.max(start, end - 29); index <= end; index++) {
            lines.push(buffer.getLine(index)?.translateToString(true, index === start ? startCol : 0, index === end ? endCol : undefined) ?? '')
        }
        return lines.map(line => line.replace(/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/gu, '')).join('\n').trim().slice(-4000)
    }

    // 断开连接并释放终端，可重复调用。
    disconnect(): void {
        this.revision++
        this.cancelCommand?.()
        this.shellProtocol = undefined
        this.promptProtocol = undefined
        this.promptReady = false
        this.ready = false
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

    // 按容器尺寸调整终端，并同步到服务端。
    fit(): void {
        if (!this.term || !this.fitAddon) {
            return
        }
        this.fitAddon.fit()
        this.sendResize()
    }

    // 向服务端发送终端行列数，尺寸未变时跳过。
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
