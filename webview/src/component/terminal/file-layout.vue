<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

@Component
class TerminalFileLayout extends Vue {
    @Ref readonly contentRef!: HTMLDivElement
    @Ref readonly dividerRef!: HTMLDivElement

    fileHeight: number | null = null
    dragging = false
    private observer: ResizeObserver | null = null
    private moveHandler: ((event: MouseEvent) => void) | null = null

    availableHeight() {
        return Math.max(0, this.contentRef.clientHeight - this.dividerRef.offsetHeight)
    }

    clamp(height: number) {
        const available = this.availableHeight()
        const minimum = Math.min(120, available / 2)
        return Math.min(Math.max(height, minimum), available - minimum)
    }

    mounted() {
        this.measure()
        this.observer = new ResizeObserver(() => this.measure())
        this.observer.observe(this.contentRef)
        this.observer.observe(this.dividerRef)
    }

    measure() {
        this.stopDrag()
        if (this.availableHeight() > 0) {
            this.fileHeight = this.clamp(this.fileHeight ?? Math.floor(this.availableHeight() * 0.6))
        }
    }

    startDrag(event: MouseEvent) {
        if (event.button !== 0) {
            return
        }
        this.stopDrag()
        const startY = event.clientY
        const startHeight = this.fileHeight ?? 0
        this.moveHandler = event => { this.fileHeight = this.clamp(startHeight + startY - event.clientY) }
        this.dragging = true
        document.addEventListener('mousemove', this.moveHandler)
        document.addEventListener('mouseup', this.stopDrag)
        document.body.classList.add('drag-resizing')
    }

    stopDrag() {
        if (this.moveHandler) {
            document.removeEventListener('mousemove', this.moveHandler)
        }
        this.moveHandler = null
        document.removeEventListener('mouseup', this.stopDrag)
        this.dragging = false
        document.body.classList.remove('drag-resizing')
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
      ref="dividerRef" class="flex-shrink-0 h-1.5 bg-slate-100 hover:bg-slate-200 cursor-row-resize transition-colors flex items-center justify-center group"
      :class="{ 'bg-slate-200': dragging }" @mousedown.prevent="startDrag"
    >
      <div class="w-8 h-0.5 rounded-full bg-slate-300 group-hover:bg-slate-400 transition-colors" :class="{ 'bg-slate-400': dragging }"></div>
    </div>
    <div class="flex-shrink-0 min-h-0 overflow-auto" :style="{ height: (fileHeight ?? 0) + 'px' }">
      <slot name="files" />
    </div>
  </div>
</template>
