<script lang="ts">
import { useId } from 'vue'
import { Component, Ref, Setup, Vue, toNative } from 'vue-facing-decorator'

@Component
class TerminalFileLayout extends Vue {
    @Ref readonly contentRef!: HTMLDivElement
    @Ref readonly dividerRef!: HTMLDivElement
    @Setup(useId) readonly filePaneId!: string

    fileHeight: number | null = null
    availableHeight = 0
    private observer: ResizeObserver | null = null
    private drag: { pointerId: number; startY: number; startHeight: number } | null = null

    // 上下两个区域各自的最小高度
    get minimumHeight() {
        return Math.min(120, this.availableHeight / 2)
    }

    // 文件区域的最大高度
    get maximumHeight() {
        return this.availableHeight - this.minimumHeight
    }

    // 是否正在拖动分隔条
    get dragging() {
        return this.drag !== null
    }

    // 设置文件区域高度，限制在允许范围内
    setFileHeight(height: number) {
        this.fileHeight = Math.min(Math.max(height, this.minimumHeight), this.maximumHeight)
    }

    // 容器尺寸变化后重新计算高度
    measure() {
        this.stopDrag()
        this.availableHeight = Math.max(0, this.contentRef.clientHeight - this.dividerRef.offsetHeight)
        if (this.availableHeight > 0) {
            this.setFileHeight(this.fileHeight ?? Math.floor(this.availableHeight * 0.6))
        }
    }

    // 开始拖动分隔条
    startDrag(event: PointerEvent) {
        if (!event.isPrimary || event.button !== 0 || this.drag) {
            return
        }

        this.dividerRef.setPointerCapture(event.pointerId)
        this.drag = { pointerId: event.pointerId, startY: event.clientY, startHeight: this.fileHeight ?? 0 }
        document.body.classList.add('drag-resizing')
    }

    // 拖动时更新高度
    moveDivider(event: PointerEvent) {
        if (this.drag?.pointerId === event.pointerId) {
            this.setFileHeight(this.drag.startHeight + this.drag.startY - event.clientY)
        }
    }

    // 结束拖动
    stopDrag(event?: PointerEvent) {
        if (!this.drag || (event && event.pointerId !== this.drag.pointerId)) {
            return
        }
        const { pointerId } = this.drag
        this.drag = null
        if (this.dividerRef.hasPointerCapture(pointerId)) {
            this.dividerRef.releasePointerCapture(pointerId)
        }
        document.body.classList.remove('drag-resizing')
    }

    // 支持用方向键、Home 和 End 调整文件区高度。
    resizeWithKeyboard(event: KeyboardEvent) {
        let height = this.fileHeight ?? 0
        switch (event.key) {
            case 'ArrowUp':
                height += 24
                break
            case 'ArrowDown':
                height -= 24
                break
            case 'Home':
                height = this.minimumHeight
                break
            case 'End':
                height = this.maximumHeight
                break
            default:
                return
        }
        event.preventDefault()
        this.setFileHeight(height)
    }

    mounted() {
        this.measure()
        this.observer = new ResizeObserver(() => this.measure())
        this.observer.observe(this.contentRef)
        this.observer.observe(this.dividerRef)
    }

    beforeUnmount() {
        this.observer?.disconnect()
        this.stopDrag()
    }
}

export default toNative(TerminalFileLayout)
</script>

<template>
  <div ref="contentRef" class="flex-1 flex flex-col min-h-0 overflow-hidden">
    <div class="flex-1 min-h-0 overflow-hidden">
      <div class="terminal-pane h-full">
        <slot name="terminal" />
      </div>
    </div>
    <div
      ref="dividerRef"
      role="separator"
      tabindex="0"
      aria-orientation="horizontal"
      :aria-label="$t('文件管理')"
      :aria-controls="filePaneId"
      :aria-valuemin="minimumHeight"
      :aria-valuemax="maximumHeight"
      :aria-valuenow="fileHeight ?? 0"
      class="group flex h-3 shrink-0 touch-none cursor-row-resize items-center justify-center bg-slate-100 transition-colors hover:bg-slate-200 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary-600 pointer-coarse:h-6"
      :class="{ 'bg-slate-200': dragging }"
      @pointerdown="startDrag"
      @pointermove="moveDivider"
      @pointerup="stopDrag"
      @pointercancel="stopDrag"
      @lostpointercapture="stopDrag"
      @keydown="resizeWithKeyboard"
    >
      <div class="w-8 h-0.5 rounded-full bg-slate-300 group-hover:bg-slate-400 transition-colors" :class="{ 'bg-slate-400': dragging }"></div>
    </div>
    <div :id="filePaneId" class="flex-shrink-0 min-h-0 overflow-auto" :style="{ height: (fileHeight ?? 0) + 'px' }">
      <slot name="files" />
    </div>
  </div>
</template>
