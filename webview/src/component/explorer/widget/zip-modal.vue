<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import BaseModal from '@/component/modal.vue'

import type { FileInfo, ExplorerAdapter } from '../types'

@Component({
    expose: ['show'],
    emits: ['success'],
    components: { BaseModal },
})
class ZipModal extends Vue {
    isOpen = false
    modalLoading = false
    adapter: ExplorerAdapter | null = null
    file: FileInfo | null = null

    show(adapter: ExplorerAdapter, file: FileInfo) {
        this.adapter = adapter
        this.file = file
        this.isOpen = true
    }

    async handleConfirm() {
        if (this.modalLoading || !this.file || !this.adapter) {
            return
        }
        this.modalLoading = true
        try {
            await this.adapter.zip?.(this.file.path)
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(ZipModal)
</script>

<template>
  <BaseModal
    v-model="isOpen"
    :title="$t('压缩确认')"
    :loading="modalLoading"
    max-width-class="max-w-lg"
    :confirm-disabled="!file"
    @confirm="handleConfirm"
  >
    <div v-if="file" class="text-center">
      <div class="empty-state-icon bg-amber-100 mx-auto">
        <i class="fas fa-file-archive text-3xl text-amber-500" aria-hidden="true"></i>
      </div>
      <p class="text-lg text-slate-700 break-words">
        {{ $t('确定要压缩') }} <strong class="text-slate-900">{{ file.name }}</strong> {{ $t('吗？') }}
      </p>
    </div>
    <template v-if="file" #footer-note>
      <p>{{ $t('压缩后的文件将保存在当前目录') }}</p>
    </template>
    <template #confirm-text>{{ $t('压缩') }}</template>
  </BaseModal>
</template>
