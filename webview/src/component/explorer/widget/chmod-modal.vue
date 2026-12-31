<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import BaseModal from '@/component/modal.vue'

import type { FileInfo, ExplorerAdapter } from '../types'

@Component({
    expose: ['show'],
    emits: ['success'],
    components: { BaseModal },
})
class ChmodModal extends Vue {
    @Setup(useId) readonly formId!: string

    readonly permissionPresets = [
        { mode: '755', symbolic: 'rwxr-xr-x' },
        { mode: '644', symbolic: 'rw-r--r--' },
        { mode: '777', symbolic: 'rwxrwxrwx' },
    ]

    isOpen = false
    modalLoading = false
    adapter: ExplorerAdapter | null = null
    formData = { path: '', mode: '' }

    // 权限值是否为三到四位八进制数
    get validMode() {
        return /^[0-7]{3,4}$/.test(this.formData.mode)
    }

    // 用于匹配预设的权限值，忽略前导零
    get selectedPresetMode() {
        const mode = this.formData.mode
        return mode.length === 4 && mode.startsWith('0') ? mode.slice(1) : mode
    }

    // 打开弹窗并载入文件当前权限
    show(adapter: ExplorerAdapter, file: FileInfo) {
        this.adapter = adapter
        this.formData.path = file.path
        this.formData.mode = file.modeOctal
        this.isOpen = true
    }

    // 提交权限修改
    async handleConfirm() {
        if (this.modalLoading || !this.validMode || !this.adapter) {
            return
        }
        this.modalLoading = true
        try {
            await this.adapter.chmod(this.formData.path, this.formData.mode)
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(ChmodModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('修改权限')" :loading="modalLoading" :confirm-disabled="!validMode" :confirm-form="formId">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label :for="`${formId}-mode`" class="form-label">{{ $t('权限') }}</label>
        <input
          :id="`${formId}-mode`" v-model="formData.mode" type="text" inputmode="numeric" :disabled="modalLoading" required
          :placeholder="$t('请输入文件权限')" class="input font-mono tracking-wider" :aria-invalid="!validMode" :aria-describedby="`${formId}-mode-help`"
        />
        <p :id="`${formId}-mode-help`" class="form-help" :class="{ 'text-red-600': !validMode }">
          {{ $t('3 或 4 位八进制数，例如：644、0755') }}
        </p>
      </div>
      <fieldset class="min-w-0">
        <legend class="form-label mb-2">{{ $t('常用权限') }}</legend>
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
          <button
            v-for="preset in permissionPresets" :key="preset.mode" type="button" :disabled="modalLoading"
            class="group select-item select-item-primary px-4 py-2.5 font-mono
                   data-[selected=false]:border-slate-200 data-[selected=false]:not-disabled:hover:bg-slate-50"
            :data-selected="selectedPresetMode === preset.mode" :aria-pressed="selectedPresetMode === preset.mode"
            @click="formData.mode = preset.mode"
          >
            <span class="flex flex-1 items-baseline justify-between gap-2 sm:flex-col sm:items-start sm:gap-0.5">
              <span class="text-sm font-semibold text-slate-800">{{ preset.mode }}</span>
              <span class="text-xs text-slate-500">{{ preset.symbolic }}</span>
            </span>
            <i class="fas fa-check invisible w-3 shrink-0 text-xs text-primary-700 group-data-[selected=true]:visible" aria-hidden="true"></i>
          </button>
        </div>
      </fieldset>
    </form>
    <template #confirm-text>{{ $t('保存') }}</template>
  </BaseModal>
</template>
