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
class UnzipModal extends Vue {
    @Setup(useId) readonly formId!: string

    isOpen = false
    modalLoading = false
    adapter: ExplorerAdapter | null = null
    file: FileInfo | null = null
    targetDir = ''

    show(adapter: ExplorerAdapter, file: FileInfo) {
        this.adapter = adapter
        this.file = file
        this.targetDir = ''
        this.isOpen = true
    }

    async handleConfirm() {
        if (this.modalLoading || !this.file || !this.adapter) {
            return
        }
        this.modalLoading = true
        try {
            await this.adapter.unzip?.(this.file.path, this.targetDir.trim() || undefined)
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(UnzipModal)
</script>

<template>
  <BaseModal
    v-model="isOpen"
    :title="$t('解压确认')"
    :loading="modalLoading"
    max-width-class="max-w-lg"
    :confirm-disabled="!file"
    :confirm-form="formId"
  >
    <div v-if="file" class="space-y-4">
      <div class="text-center">
        <div class="empty-state-icon bg-amber-100 mx-auto">
          <i class="fas fa-expand-arrows-alt text-3xl text-amber-500" aria-hidden="true"></i>
        </div>
        <p class="text-lg text-slate-700 break-words">
          {{ $t('确定要解压') }} <strong class="text-slate-900">{{ file.name }}</strong> {{ $t('吗？') }}
        </p>
      </div>
      <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
        <div>
          <label for="fmUnzipTarget" class="form-label">{{ $t('目标目录') }}</label>
          <div class="relative">
            <div class="absolute inset-y-0 left-0 pl-4 flex items-center pointer-events-none">
              <i class="fas fa-folder text-slate-400"></i>
            </div>
            <input
              id="fmUnzipTarget"
              v-model="targetDir"
              type="text"
              :disabled="modalLoading"
              class="input pl-11"
            >
          </div>
          <p class="form-help">
            {{ $t('目标目录留空时，文件将解压到当前目录；只能输入目录名，不允许包含 / 等路径分隔符') }}
            {{ $t('例如：') }}<code>output</code>
          </p>
        </div>
      </form>
    </div>
    <template #confirm-text>{{ $t('解压') }}</template>
  </BaseModal>
</template>
