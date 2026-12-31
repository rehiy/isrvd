<script lang="ts">
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

// 已打开的弹窗，最后一项位于最上层
const openDialogs: HTMLDivElement[] = []

// 弹窗层级栈：后打开的弹窗压在前一个之上，避免嵌套弹窗（如确认框）被遮住
const modalLayers: number[] = []

// 返回最上层弹窗
function topDialog() {
    return openDialogs[openDialogs.length - 1]
}

@Component({
    expose: ['open', 'close'],
    emits: ['update:modelValue', 'confirm', 'cancel', 'refresh']
})
class BaseModal extends Vue {
    // ─── Props ───
    @Prop({ type: Boolean, default: false }) readonly modelValue!: boolean
    @Prop({ type: String, default: '' }) readonly title!: string
    @Prop({ type: String, default: '' }) readonly subtitle!: string
    @Prop({ type: Boolean, default: false }) readonly loading!: boolean
    @Prop({ type: Boolean, default: undefined }) readonly confirmLoading!: boolean | undefined
    @Prop({ type: String, default: '' }) readonly confirmForm!: string
    @Prop({ type: Boolean, default: false }) readonly confirmDisabled!: boolean
    @Prop({ type: Boolean, default: false }) readonly allowCloseWhileLoading!: boolean
    @Prop({ type: String, default: 'btn-primary' }) readonly confirmClass!: string
    @Prop({ type: Boolean, default: true }) readonly showConfirm!: boolean
    @Prop({ type: Boolean, default: false }) readonly showRefresh!: boolean
    @Prop({ type: Boolean, default: false }) readonly refreshLoading!: boolean
    @Prop({ type: String, default: '' }) readonly refreshLabel!: string
    @Prop({ type: String, default: 'px-4 py-6 sm:px-6 overflow-y-auto' }) readonly bodyClass!: string
    @Prop({ type: String, default: 'info' }) readonly footerNoteTone!: 'info' | 'warning' | 'danger'

    // ─── Refs ───
    @Ref readonly modalRef!: HTMLDivElement
    @Ref readonly dialogRef!: HTMLDivElement

    // ─── 数据属性 ───
    isOpen = this.modelValue
    mouseDownTarget: EventTarget | null = null
    layer = 0
    private layerAcquired = false
    private activeDialog: HTMLDivElement | null = null
    private previousFocus: HTMLElement | null = null

    // ─── 计算属性 ───
    // 底部提示的图标与颜色
    get footerNoteStyle() {
        switch (this.footerNoteTone) {
            case 'danger': return { icon: 'fa-triangle-exclamation', color: 'text-red-600' }
            case 'warning': return { icon: 'fa-triangle-exclamation', color: 'text-amber-700' }
            default: return { icon: 'fa-circle-info', color: 'text-slate-600' }
        }
    }

    // 确认操作是否进行中
    get confirmBusy() {
        return this.confirmLoading ?? this.loading
    }

    // 是否不可确认
    get confirmBlocked() {
        return this.loading || this.confirmDisabled || this.confirmBusy
    }

    // 是否不可关闭
    get cancelBlocked() {
        return this.confirmBusy && !this.allowCloseWhileLoading
    }

    // 是否不可刷新
    get refreshBlocked() {
        return this.refreshLoading || this.loading || this.confirmBusy
    }

    // 刷新按钮文案
    get refreshText() {
        return this.refreshLabel || this.$t('刷新')
    }

    // ─── 监听器 ───
    // 同步父组件传入的开关状态
    @Watch('modelValue')
    onModelValueChange(val: boolean) {
        this.isOpen = val
    }

    // 随弹窗开关登记或释放层级，并接管、归还焦点。
    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.releaseLayer()
            this.deactivateDialog()
            return
        }

        this.acquireLayer()
        this.previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
        void this.$nextTick(() => {
            if (!this.isOpen || this.activeDialog || !this.dialogRef) {
                return
            }
            const dialog = this.dialogRef
            this.activeDialog = dialog
            openDialogs.push(dialog)
            document.documentElement.classList.add('modal-open')
            if (!dialog.contains(document.activeElement)) {
                dialog.focus({ preventScroll: true })
            }
        })
    }

    // ─── 方法 ───
    // 打开弹窗
    open() {
        this.isOpen = true
        this.$emit('update:modelValue', true)
    }

    // 关闭弹窗
    close() {
        this.isOpen = false
        this.$emit('update:modelValue', false)
    }

    // ─── 层级 ───
    // 占用一个层级，使后打开的弹窗位于上方
    private acquireLayer() {
        if (this.layerAcquired) {
            return
        }
        this.layer = (modalLayers[modalLayers.length - 1] ?? -1) + 1
        modalLayers.push(this.layer)
        this.layerAcquired = true
    }

    // 释放占用的层级
    private releaseLayer() {
        if (!this.layerAcquired) {
            return
        }
        const index = modalLayers.indexOf(this.layer)
        if (index >= 0) {
            modalLayers.splice(index, 1)
        }
        this.layerAcquired = false
    }

    // 触发确认；使用表单提交时由表单处理
    handleConfirm() {
        if (this.confirmForm || this.confirmBlocked || !this.showConfirm) {
            return
        }
        this.$emit('confirm')
    }

    // 取消并关闭弹窗
    handleCancel() {
        if (this.cancelBlocked) {
            return
        }
        this.$emit('cancel')
        this.close()
    }

    // 记录按下位置，避免拖选文字到遮罩时误关闭
    handleBackdropMouseDown(e: MouseEvent) {
        this.mouseDownTarget = e.target
    }

    // 按下与松开都在遮罩上时才关闭
    handleBackdropClick(e: MouseEvent) {
        // 只有 mousedown 和 mouseup 都落在遮罩层本身时才关闭
        // 防止在表单内拖拽选中文字后鼠标松开偏移到遮罩层触发误关闭
        if (e.target === this.modalRef && this.mouseDownTarget === this.modalRef) {
            this.handleCancel()
        }
        this.mouseDownTarget = null
    }

    // 将弹窗移出栈并恢复焦点；仅栈顶弹窗关闭时才移动焦点。
    deactivateDialog() {
        const dialog = this.activeDialog
        const previousFocus = this.previousFocus
        this.activeDialog = null
        this.previousFocus = null
        if (!dialog) {
            return
        }

        const wasTop = topDialog() === dialog
        openDialogs.splice(openDialogs.indexOf(dialog), 1)
        if (!openDialogs.length) {
            document.documentElement.classList.remove('modal-open')
        }
        if (!wasTop) {
            return
        }

        void this.$nextTick(() => {
            const remaining = topDialog()
            if (previousFocus?.isConnected && (!remaining || remaining.contains(previousFocus))) {
                previousFocus.focus({ preventScroll: true })
            } else {
                remaining?.focus({ preventScroll: true })
            }
        })
    }

    // 焦点移出最上层弹窗时将其移回
    handleFocusIn(event: FocusEvent) {
        const dialog = this.activeDialog
        if (this.isOpen && dialog && topDialog() === dialog && event.target instanceof Node && !dialog.contains(event.target)) {
            dialog.focus({ preventScroll: true })
        }
    }

    // 栈顶弹窗响应 Escape 关闭，并把 Tab 焦点限制在弹窗内。
    handleKeydown(event: KeyboardEvent) {
        const dialog = this.activeDialog
        if (!this.isOpen || !dialog || topDialog() !== dialog || event.defaultPrevented) {
            return
        }

        if (event.key === 'Escape') {
            // CodeMirror 的 Escape 保留给编辑器。
            if (!(event.target instanceof Element && event.target.closest('.cm-editor'))) {
                event.preventDefault()
                this.handleCancel()
            }
            return
        }

        if (event.key !== 'Tab') {
            return
        }
        const controls = Array.from(dialog.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea, [tabindex], [contenteditable="true"]'))
            .filter(control => control.tabIndex >= 0 && !control.matches(':disabled') && !control.closest('[inert]') && control.getClientRects().length > 0 && getComputedStyle(control).visibility !== 'hidden')
        const first = controls[0]
        const last = controls[controls.length - 1]
        const focused = document.activeElement
        const boundary = event.shiftKey ? first : last
        if (focused === boundary || !controls.some(control => control === focused)) {
            event.preventDefault()
            const next = (event.shiftKey ? last : first) ?? dialog
            next.focus()
        }
    }

    // ─── 生命周期 ───
    mounted() {
        document.addEventListener('keydown', this.handleKeydown)
        document.addEventListener('focusin', this.handleFocusIn)
        if (this.isOpen) {
            this.onOpenChange(true)
        }
    }

    unmounted() {
        document.removeEventListener('keydown', this.handleKeydown)
        document.removeEventListener('focusin', this.handleFocusIn)
        this.releaseLayer()
        this.deactivateDialog()
    }
}

export default toNative(BaseModal)
</script>

<template>
  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-300 ease-out motion-reduce:transition-none"
      enter-from-class="opacity-0"
      enter-to-class="opacity-100"
      leave-active-class="transition duration-200 ease-in motion-reduce:transition-none"
      leave-from-class="opacity-100"
      leave-to-class="opacity-0"
    >
      <div
        v-if="isOpen"
        ref="modalRef"
        class="fixed inset-0 flex items-center justify-center p-4 modal-backdrop backdrop-blur-sm"
        :style="{ '--modal-layer': layer }"
        @mousedown="handleBackdropMouseDown"
        @click="handleBackdropClick"
      >
        <div ref="dialogRef" tabindex="-1" class="modal-card motion-safe:animate-scale-in" role="dialog" aria-modal="true" :aria-label="title || undefined" :aria-busy="loading">
          <!-- Header -->
          <header class="flex min-h-16 shrink-0 items-center justify-between gap-3 border-b border-slate-200/50 px-4 py-1.5 sm:px-6">
            <div class="min-w-0 flex-1">
              <h1 class="title-text leading-6" :class="{ 'line-clamp-2 whitespace-normal wrap-anywhere': !subtitle }" :title="title">{{ title }}</h1>
              <p v-if="subtitle" class="item-subtitle" :title="subtitle">{{ subtitle }}</p>
            </div>
            <div class="action-group">
              <slot name="header-actions"></slot>
              <button
                v-if="showRefresh" type="button" class="btn-icon-sm"
                :title="refreshText" :aria-label="refreshText" :aria-busy="refreshLoading" :disabled="refreshBlocked" @click="$emit('refresh')"
              >
                <i class="fas fa-rotate text-sm" :class="{ 'fa-spin': refreshLoading }" aria-hidden="true"></i>
              </button>
              <button type="button" class="btn-icon-sm" :title="$t('关闭')" :aria-label="$t('关闭')" :disabled="cancelBlocked" @click="handleCancel">
                <i class="fas fa-times text-sm" aria-hidden="true"></i>
              </button>
            </div>
          </header>

          <!-- Body -->
          <div :class="['relative flex-1 min-h-0', bodyClass]" :inert="loading">
            <slot></slot>
          </div>

          <!-- Footer -->
          <div class="modal-footer">
            <div v-if="$slots['footer-note']" class="modal-footer-note" :class="footerNoteStyle.color" :inert="loading">
              <i class="fas w-4 shrink-0 text-center" :class="footerNoteStyle.icon" aria-hidden="true"></i>
              <div class="modal-footer-note-text">
                <slot name="footer-note"></slot>
              </div>
            </div>
            <div class="modal-footer-actions">
              <slot name="cancel">
                <button type="button" class="btn btn-secondary" :disabled="cancelBlocked" @click="handleCancel">
                  <slot name="cancel-text">{{ $t('取消') }}</slot>
                </button>
              </slot>
              <button v-if="showConfirm" :type="confirmForm ? 'submit' : 'button'" :form="confirmForm || undefined" class="btn" :class="confirmClass" :disabled="confirmBlocked" :aria-busy="confirmBusy" @click="handleConfirm">
                <i v-if="confirmBusy" class="fas fa-spinner fa-spin" aria-hidden="true"></i>
                <slot name="confirm-text">{{ $t('确认') }}</slot>
              </button>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
