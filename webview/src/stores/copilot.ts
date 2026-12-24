import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import type { TerminalAdapter } from '@/component/terminal'

// 侧栏开合控制由 CopilotSidebar 的 toggle-button 插槽提供，
// 经此 store 转交给顶栏按钮，避免侧栏(z-1200)覆盖 header(z-30)。
interface SidebarCtl {
    isOpen: boolean
    toggle: () => void
}

export const useCopilotStore = defineStore('copilot', () => {
    const sidebarOpen = ref(false)
    const sidebarReady = ref(false)
    let ctl: SidebarCtl | null = null
    const terminal = shallowRef<{ target: string; adapter: TerminalAdapter; canUse: () => boolean } | null>(null)

    function bindTerminal(target: string, adapter: TerminalAdapter, canUse: () => boolean) {
        terminal.value = { target, adapter, canUse }
    }

    function unbindTerminal(adapter: TerminalAdapter | null) {
        if (terminal.value?.adapter === adapter) {
            terminal.value = null
        }
    }

    function bindSidebar(c: SidebarCtl) {
        ctl = c
        sidebarOpen.value = c.isOpen
        sidebarReady.value = true
    }

    function unbindSidebar() {
        ctl = null
        sidebarOpen.value = false
        sidebarReady.value = false
    }

    function toggleSidebar() {
        ctl?.toggle()
    }

    return { sidebarOpen, sidebarReady, bindSidebar, unbindSidebar, toggleSidebar, terminal, bindTerminal, unbindTerminal }
})
