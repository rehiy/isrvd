<script lang="ts">
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

@Component({
    expose: ['open', 'close'],
    emits: ['update:modelValue', 'confirm', 'cancel']
})
class BaseModal extends Vue {
    @Prop({ type: Boolean, default: false }) readonly modelValue!: boolean
    @Prop({ type: String, default: '' }) readonly title!: string
    @Prop({ type: String, default: '' }) readonly subtitle!: string
    @Prop({ type: Boolean, default: false }) readonly loading!: boolean
    @Prop({ type: Boolean, default: false }) readonly confirmDisabled!: boolean
    @Prop({ type: Boolean, default: false }) readonly closeDisabled!: boolean
    @Prop({ type: Boolean, default: false }) readonly allowCloseWhileLoading!: boolean
    @Prop({ type: String, default: 'btn-primary' }) readonly confirmClass!: string
    @Prop({ type: Boolean, default: true }) readonly showConfirm!: boolean
    @Prop({ type: String, default: 'max-w-3xl' }) readonly maxWidthClass!: string
    @Prop({ type: String, default: 'px-4 py-6 sm:px-6 overflow-y-auto' }) readonly bodyClass!: string

    // ─── Refs ───
    @Ref readonly modalRef!: HTMLDivElement

    // ─── 数据属性 ───
    isOpen = this.modelValue
    mouseDownTarget: EventTarget | null = null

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
        if (this.loading || this.confirmDisabled || !this.showConfirm) {
            return
        }
        this.$emit('confirm')
    }

    handleSubmit(event: Event) {
        if (this.loading || this.confirmDisabled || !this.showConfirm) {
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

    handleEscape(e: KeyboardEvent) {
        // 代码编辑器内 Tab 用于缩进，Esc 后再按 Tab 才能移出焦点，此时不关闭弹窗
        if (e.target instanceof Element && e.target.closest('.cm-editor')) {
            return
        }
        if (e.key === 'Escape' && this.isOpen) {
            this.handleCancel()
        }
    }

    // ─── 生命周期 ───
    mounted() {
        document.addEventListener('keydown', this.handleEscape)
    }

    unmounted() {
        document.removeEventListener('keydown', this.handleEscape)
    }
}

export default toNative(BaseModal)
</script>

<template>
  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-300 ease-out"
      enter-from-class="opacity-0"
      enter-to-class="opacity-100"
      leave-active-class="transition duration-200 ease-in"
      leave-from-class="opacity-100"
      leave-to-class="opacity-0"
    >
      <div
        v-if="isOpen"
        ref="modalRef"
        class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-900/60 backdrop-blur-sm"
        @mousedown="handleBackdropMouseDown"
        @click="handleBackdropClick"
      >
        <div class="w-full modal-card animate-scale-in flex flex-col overflow-hidden" :class="maxWidthClass" role="dialog" aria-modal="true" :aria-label="title || undefined" :aria-busy="loading">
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
          <div class="flex flex-wrap justify-end gap-3 px-4 py-4 sm:px-6 border-t border-slate-200/50 bg-slate-50/50 flex-shrink-0">
            <button type="button" class="btn btn-secondary" :disabled="closeDisabled || (loading && !allowCloseWhileLoading)" @click="handleCancel">
              {{ showConfirm ? $t('取消') : $t('关闭') }}
            </button>
            <button v-if="showConfirm" type="button" class="btn" :class="confirmClass" :disabled="loading || confirmDisabled" :aria-busy="loading" @click="handleConfirm">
              <i v-if="loading" class="fas fa-spinner fa-spin" aria-hidden="true"></i>
              <slot name="confirm-text">{{ $t('确认') }}</slot>
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
@reference "../assets/style.css";

@layer theme, base, components, utilities;

@layer components {
    .modal-card {
        @apply bg-white rounded-xl shadow-2xl border border-slate-200;
        max-height: calc(100vh - 2rem);
        max-height: calc(100dvh - 2rem);
    }
}
</style>
