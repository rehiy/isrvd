import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import type { TerminalAdapter } from '@/component/terminal'

// 侧栏开合控制由 CopilotSidebar 的 toggle-button 插槽提供，
// 经此 store 转交给顶栏按钮，避免侧栏(z-1200)覆盖 header(z-30)。
interface SidebarCtl {
    isOpen: boolean
    toggle: () => void
}

// AI 助手侧栏与当前终端的状态
export const useCopilotStore = defineStore('copilot', () => {
    const sidebarOpen = ref(false)
    const sidebarReady = ref(false)
    let ctl: SidebarCtl | null = null
    const terminal = shallowRef<{ target: string; adapter: TerminalAdapter; canUse: () => boolean } | null>(null)

    // 登记可供助手使用的终端
    function bindTerminal(target: string, adapter: TerminalAdapter, canUse: () => boolean) {
        terminal.value = { target, adapter, canUse }
    }

    // 取消登记，仅当仍是该终端时生效
    function unbindTerminal(adapter: TerminalAdapter | null) {
        if (terminal.value?.adapter === adapter) {
            terminal.value = null
        }
    }

    // 登记侧栏控制器
    function bindSidebar(c: SidebarCtl) {
        ctl = c
        sidebarOpen.value = c.isOpen
        sidebarReady.value = true
    }

    // 取消登记侧栏
    function unbindSidebar() {
        ctl = null
        sidebarOpen.value = false
        sidebarReady.value = false
    }

    // 切换侧栏
    function toggleSidebar() {
        ctl?.toggle()
    }

    return { sidebarOpen, sidebarReady, bindSidebar, unbindSidebar, toggleSidebar, terminal, bindTerminal, unbindTerminal }
})
