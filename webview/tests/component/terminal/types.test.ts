import { Terminal } from '@xterm/xterm'
import { describe, expect, it, onTestFinished, vi } from 'vitest'

import * as terminal from '@/component/terminal'
import FileLayout from '@/component/terminal/file-layout.vue'
import Panel from '@/component/terminal/panel.vue'
import { isTerminalCommand } from '@/component/terminal/types'
import { expectVueComponents } from '../../support/component'
import { stubAdapter } from '../../support/fixtures'

// 仅替换网络和 DOM 渲染，输入、回显与 OSC 都经过实际连接的事件处理。
function connectTerminal(shellIntegration = false) {
    const socket = { readyState: WebSocket.OPEN, send: vi.fn(), close: vi.fn(), onmessage: vi.fn<(event: { data: string }) => void>() }
    vi.stubGlobal('WebSocket', class {
        static OPEN = socket.readyState
        constructor() { return socket }
    })
    const open = vi.spyOn(Terminal.prototype, 'open').mockImplementation(() => {})
    const ws = new terminal.WsTerminal('ws://example.invalid/shell', shellIntegration)
    ws.connect(document.createElement('div'))
    const term = open.mock.contexts[0] as Terminal
    const controller = new AbortController()
    onTestFinished(() => {
        controller.abort()
        ws.disconnect()
        vi.useRealTimers()
    })
    const receive = (data: string) => socket.onmessage({ data })
    const write = (data: string) => {
        receive(data)
        return new Promise<void>(resolve => term.write('', resolve))
    }
    return { ws, term, receive, write, send: socket.send, controller, signal: controller.signal }
}

describe('component/terminal', () => {
    it('exposes a disconnected terminal contract', () => {
        expect(terminal.TerminalPanel).toBe(Panel)
        const ws: terminal.TerminalAdapter = new terminal.WsTerminal('ws://example.invalid/shell')
        expect(ws.connected).toBe(false)
        expect(ws.active).toBe(false)
        expect(ws.executeCommandAndObserve('pwd', new AbortController().signal)).toBeUndefined()
        expect(ws.readOutput()).toBeUndefined()
        expect(ws.disconnect()).toBeUndefined()
    })

    it('reads at most 30 recent plain-text buffer lines and 4000 characters', async () => {
        const { ws, term, write } = connectTerminal()
        term.resize(200, 40)
        await write(Array.from({ length: 35 }, (_, row) => `line ${row + 1}`).join('\r\n') + '\r\n\x1b[31mplain\x1b[0m')
        const lines = ws.readOutput()?.split('\n')
        expect(lines).toHaveLength(30)
        expect(lines?.[0]).toBe('line 7')
        expect(lines?.[29]).toBe('plain')
        term.reset()
        await write('x'.repeat(5000) + 'end')
        expect(ws.readOutput()).toHaveLength(4000)
        expect(ws.readOutput()?.endsWith('end')).toBe(true)
    })

    it('submits one original line and captures new socket output after 2 seconds of silence', async () => {
        vi.useFakeTimers()
        const { ws, receive, send, signal } = connectTerminal()
        receive('old output\r\nprompt> ')
        expect(ws.executeCommandAndObserve('pwd\r', signal)).toBeUndefined()
        const result = ws.executeCommandAndObserve('pwd', signal)
        expect(result).toBeDefined()
        expect(send).toHaveBeenCalledExactlyOnceWith('pwd\r')
        const resolved = vi.fn()
        void result?.then(resolved)
        receive('pwd\r\nfirst\r\n')
        await vi.advanceTimersByTimeAsync(1_500)
        receive('\x1b[32msecond\x1b[0m\r\nprompt> ')
        await vi.advanceTimersByTimeAsync(1_999)
        expect(resolved).not.toHaveBeenCalled()
        await vi.advanceTimersByTimeAsync(2)
        await expect(result).resolves.toBe('pwd\nfirst\nsecond\nprompt>')
    })

    it('stops observing without output on timeout, manual input or abort', async () => {
        vi.useFakeTimers()
        const { ws, term, receive, signal, controller } = connectTerminal()
        receive('prompt> ')
        const silent = ws.executeCommandAndObserve('pwd', signal)
        expect(silent).toBeDefined()
        receive('')
        await vi.advanceTimersByTimeAsync(15_000)
        await expect(silent).resolves.toBeUndefined()
        const interrupted = ws.executeCommandAndObserve('pwd', signal)
        receive('partial')
        term.input('manual input')
        await expect(interrupted).resolves.toBeUndefined()
        const aborted = ws.executeCommandAndObserve('pwd', signal)
        expect(aborted).toBeDefined()
        controller.abort()
        await expect(aborted).resolves.toBeUndefined()
        expect(ws.executeCommandAndObserve('pwd', signal)).toBeUndefined()
    })

    it('waits for matching markers and excludes text outside the command bounds', async () => {
        const { ws, send, signal, write } = connectTerminal(true)
        const marker = (value: string) => `\x1b]133;${value}\x07`
        await write(`\x1b[?2004hold output\r\n${marker('B')}${marker('A')}prompt> \x1b]633;B\x07`)
        expect(ws.tracksCommands).toBe(false)
        expect(ws.executeCommandAndWait('pwd', signal)).toBeUndefined()
        await write(marker('B'))
        expect(ws.tracksCommands).toBe(true)
        const command = 'pwd && ls -la'
        const result = ws.executeCommandAndWait(command, signal)
        expect(result).toBeDefined()
        const resolved = vi.fn()
        void result?.then(resolved)
        expect(send).toHaveBeenCalledExactlyOnceWith(`\x1b[200~${command}\x1b[201~\r`)
        await write(`${command}\r\n${marker('C')}\x1b[31mresult\x1b[0m${marker('D;7')}${marker('B')}`)
        expect(resolved).not.toHaveBeenCalled()
        await write(`\r\n${marker('A')}next prompt\x1b]633;B\x07`)
        expect(resolved).not.toHaveBeenCalled()
        expect(ws.executeCommandAndWait('ls', signal)).toBeUndefined()
        await write(marker('B'))
        await expect(result).resolves.toEqual({ exitCode: 7, output: 'result' })
    })

    it.each(['', 'D', 'D;999'])('does not confirm an exit code with an incomplete finish marker (%s)', async finishMarker => {
        const { ws, write, signal } = connectTerminal(true)
        const marker = (value: string) => `\x1b]633;${value}\x07`
        await write(`${marker('A')}prompt> ${marker('B')}`)
        const result = ws.executeCommandAndWait('pwd', signal)
        expect(result).toBeDefined()
        const resolved = vi.fn()
        void result?.then(resolved)
        await write(`${marker('D;0')}${marker('C')}\r\n\r\nprompt> `)
        expect(resolved).not.toHaveBeenCalled()
        await write(`${finishMarker ? marker(finishMarker) : ''}${marker('A')}prompt> ${marker('B')}`)
        await expect(result).resolves.toBeUndefined()
    })

    it('keeps empty tracked output distinct from a canceled capture', async () => {
        const { ws, write, signal } = connectTerminal(true)
        const prompt = '\x1b]633;A\x07prompt> \x1b]633;B\x07'
        await write(prompt)
        const empty = ws.executeCommandAndWait('true', signal)
        await write(`\x1b]633;C\x07\x1b]633;D;0\x07${prompt}`)
        await expect(empty).resolves.toEqual({ output: '', exitCode: 0 })
        const interrupted = ws.executeCommandAndWait('pwd', signal)
        await write('\x1b[?1049h')
        await expect(interrupted).resolves.toBeUndefined()
    })

    it('drops command tracking on timeout or abort and waits for a new prompt', async () => {
        const { ws, write, controller, signal } = connectTerminal(true)
        const prompt = '\x1b]633;A\x07prompt> \x1b]633;B\x07'
        await write(prompt)
        vi.useFakeTimers()
        const timedOut = ws.executeCommandAndWait('pwd', signal)
        expect(timedOut).toBeDefined()
        expect(ws.executeCommandAndWait('pwd', signal)).toBeUndefined()
        await vi.advanceTimersByTimeAsync(120_000)
        await expect(timedOut).resolves.toBeUndefined()
        expect(ws.executeCommandAndWait('pwd', signal)).toBeUndefined()
        vi.useRealTimers()
        await write(prompt)
        const aborted = ws.executeCommandAndWait('pwd', signal)
        expect(aborted).toBeDefined()
        controller.abort()
        await expect(aborted).resolves.toBeUndefined()
    })

    it('rejects empty commands, return keys, and terminal control characters', () => {
        expect(isTerminalCommand('printf "%s" "测试"')).toBe(true)
        for (const command of ['', '  ', 'pwd\n', 'pwd\r', 'pwd\t', 'pwd\x1b', 'pwd\u2028', 'pwd\u202e', 'x'.repeat(4097)]) {
            expect(isTerminalCommand(command)).toBe(false)
        }
    })

    it('exports layout and panel components', () => {
        expectVueComponents([FileLayout, [Panel, { adapter: stubAdapter }]])
    })
})
