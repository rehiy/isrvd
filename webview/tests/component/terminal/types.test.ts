import { describe, expect, it } from 'vitest'

import * as terminal from '@/component/terminal'
import FileLayout from '@/component/terminal/file-layout.vue'
import Panel from '@/component/terminal/panel.vue'
import { expectVueComponents } from '../../support/component'
import { stubAdapter } from '../../support/fixtures'

describe('component/terminal', () => {
    it('exposes a disconnected terminal contract', () => {
        expect(terminal.TerminalPanel).toBe(Panel)
        const ws = new terminal.WsTerminal('ws://example.invalid/shell')
        expect(ws.connected).toBe(false)
        expect(ws.active).toBe(false)
        expect(ws.disconnect()).toBeUndefined()
    })

    it('exports layout and panel components', () => {
        expectVueComponents([FileLayout, [Panel, { adapter: stubAdapter }]])
    })
})
