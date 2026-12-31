<script lang="ts">
/**
 * 通用终端面板组件
 *
 * Props：
 *   adapter   终端适配器（必填），实现 connect / disconnect / fit
 *
 * Expose：
 *   connect()     手动连接
 *   disconnect()  手动断开
 *
 * 用法：
 *   <TerminalPanel :adapter="adapter" />
 */
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import type { TerminalAdapter } from './types'

@Component({ expose: ['connect', 'disconnect'] })
class TerminalPanel extends Vue {
    @Prop({ required: true }) adapter!: TerminalAdapter

    @Ref readonly xtermRef!: HTMLDivElement

    private resizeObserver: ResizeObserver | null = null

    // 切换终端时断开旧连接并重新连接
    @Watch('adapter')
    onAdapterChange(next: TerminalAdapter, prev: TerminalAdapter) {
        if (next === prev) {
            return
        }
        prev.disconnect()
        this.$nextTick(() => this.connect())
    }

    // 会话进行中关闭/刷新页面时，请浏览器弹出离开确认，避免误中断正在执行的命令
    onBeforeUnload = (event: BeforeUnloadEvent) => {
        if (!this.adapter.active) {
            return
        }
        event.preventDefault()
        event.returnValue = ''
    }

    // 将适配器连接到终端
    connect() {
        this.adapter.connect(this.xtermRef)
    }

    // 断开终端
    disconnect() {
        this.adapter.disconnect()
    }

    mounted() {
        window.addEventListener('beforeunload', this.onBeforeUnload)
        this.connect()
        // ResizeObserver 监听容器变化，触发 fit（处理分隔条拖拽等场景）
        this.resizeObserver = new ResizeObserver(() => this.adapter.fit())
        this.resizeObserver.observe(this.xtermRef)
    }

    unmounted() {
        window.removeEventListener('beforeunload', this.onBeforeUnload)
        this.resizeObserver?.disconnect()
        this.resizeObserver = null
        this.disconnect()
    }
}

export default toNative(TerminalPanel)
</script>

<template>
  <div ref="xtermRef" class="h-full w-full rounded-lg overflow-hidden"></div>
</template>
