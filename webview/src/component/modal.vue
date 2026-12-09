<script lang="ts">
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

const openDialogs: HTMLDivElement[] = []

function topDialog() {
    return openDialogs[openDialogs.length - 1]
}

@Component({
    expose: ['open', 'close'],
    emits: ['update:modelValue', 'confirm', 'cancel']
})
class BaseModal extends Vue {
    @Prop({ type: Boolean, default: false }) readonly modelValue!: boolean
    @Prop({ type: String, default: '' }) readonly title!: string
    @Prop({ type: String, default: '' }) readonly subtitle!: string
    @Prop({ type: Boolean, default: false }) readonly loading!: boolean
    @Prop({ type: Boolean, default: undefined }) readonly confirmLoading!: boolean | undefined
    @Prop({ type: Boolean, default: false }) readonly inlineFooterNote!: boolean
    @Prop({ type: Boolean, default: false }) readonly confirmDisabled!: boolean
    @Prop({ type: Boolean, default: false }) readonly closeDisabled!: boolean
    @Prop({ type: Boolean, default: false }) readonly allowCloseWhileLoading!: boolean
    @Prop({ type: String, default: 'btn-primary' }) readonly confirmClass!: string
    @Prop({ type: Boolean, default: true }) readonly showConfirm!: boolean
    @Prop({ type: String, default: 'max-w-3xl' }) readonly maxWidthClass!: string
    @Prop({ type: String, default: 'px-4 py-6 sm:px-6 overflow-y-auto' }) readonly bodyClass!: string

    // ─── Refs ───
    @Ref readonly modalRef!: HTMLDivElement
    @Ref readonly dialogRef!: HTMLDivElement

    // ─── 数据属性 ───
    isOpen = this.modelValue
    mouseDownTarget: EventTarget | null = null
    private activeDialog: HTMLDivElement | null = null
    private previousFocus: HTMLElement | null = null

    // ─── 监听器 ───
    @Watch('modelValue')
    onModelValueChange(val: boolean) {
        this.isOpen = val
    }

    // ─── 方法 ───
    open() {
        this.isOpen = true
        this.$emit('update:modelValue', true)
    }

    close() {
        this.isOpen = false
        this.$emit('update:modelValue', false)
    }

    handleConfirm() {
        if (this.loading || this.confirmLoading || this.confirmDisabled || !this.showConfirm) {
            return
        }
        this.$emit('confirm')
    }

    handleSubmit(event: Event) {
        if (this.loading || this.confirmLoading || this.confirmDisabled || !this.showConfirm) {
            event.preventDefault()
            event.stopPropagation()
        }
    }

    handleCancel() {
        if (this.closeDisabled || (this.loading && !this.allowCloseWhileLoading)) {
            return
        }
        this.$emit('cancel')
        this.close()
    }

    handleBackdropMouseDown(e: MouseEvent) {
        this.mouseDownTarget = e.target
    }

    handleBackdropClick(e: MouseEvent) {
        // 只有 mousedown 和 mouseup 都落在遮罩层本身时才关闭
        // 防止在表单内拖拽选中文字后鼠标松开偏移到遮罩层触发误关闭
        if (e.target === this.modalRef && this.mouseDownTarget === this.modalRef) {
            this.handleCancel()
        }
        this.mouseDownTarget = null
    }

    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.deactivateDialog()
            return
        }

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

    handleFocusIn(event: FocusEvent) {
        const dialog = this.activeDialog
        if (this.isOpen && dialog && topDialog() === dialog && event.target instanceof Node && !dialog.contains(event.target)) {
            dialog.focus({ preventScroll: true })
        }
    }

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
        class="fixed inset-0 z-50 flex items-center justify-center p-4 modal-backdrop backdrop-blur-sm"
        @mousedown="handleBackdropMouseDown"
        @click="handleBackdropClick"
      >
        <div ref="dialogRef" tabindex="-1" class="w-full modal-card motion-safe:animate-scale-in flex flex-col overflow-hidden" :class="maxWidthClass" role="dialog" aria-modal="true" :aria-label="title || undefined" :aria-busy="loading">
          <!-- Header -->
          <div class="flex items-start justify-between gap-3 px-4 py-4 sm:px-6 border-b border-slate-200/50 flex-shrink-0">
            <div class="min-w-0 flex-1 self-center">
              <h1 class="title-text line-clamp-2 whitespace-normal wrap-anywhere" :title="title">{{ title }}</h1>
              <p v-if="subtitle" class="item-subtitle" :title="subtitle">{{ subtitle }}</p>
            </div>
            <div class="action-group">
              <slot name="header-actions"></slot>
              <button type="button" class="btn-icon-sm" :aria-label="$t('关闭')" :disabled="closeDisabled || (loading && !allowCloseWhileLoading)" @click="handleCancel">
                <i class="fas fa-times" aria-hidden="true"></i>
              </button>
            </div>
          </div>

          <!-- Body -->
          <div :class="['relative flex-1 min-h-0', bodyClass]" :inert="loading" @submit.capture="handleSubmit">
            <slot></slot>
          </div>

          <!-- Footer -->
          <div class="modal-footer" :class="{ 'modal-footer-inline': inlineFooterNote }">
            <div v-if="$slots['footer-note']" class="modal-footer-note" :tabindex="inlineFooterNote ? 0 : undefined">
              <slot name="footer-note"></slot>
            </div>
            <button type="button" class="btn btn-secondary" :disabled="closeDisabled || (loading && !allowCloseWhileLoading)" @click="handleCancel">
              {{ showConfirm ? $t('取消') : $t('关闭') }}
            </button>
            <button v-if="showConfirm" type="button" class="btn" :class="confirmClass" :disabled="loading || confirmDisabled || confirmLoading" :aria-busy="confirmLoading ?? loading" @click="handleConfirm">
              <i v-if="confirmLoading ?? loading" class="fas fa-spinner fa-spin" aria-hidden="true"></i>
              <slot name="confirm-text">{{ $t('确认') }}</slot>
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
