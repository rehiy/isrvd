<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import BaseModal from '@/component/modal.vue'

import type { FileInfo, ExplorerAdapter } from '../types'

@Component({
    expose: ['show'],
    emits: ['success'],
    components: { BaseModal },
})
class DeleteModal extends Vue {
    isOpen = false
    loading = false
    adapter: ExplorerAdapter | null = null
    files: FileInfo[] = []

    get hasDir() { return this.files.some(f => f.isDir) }
    get targetText() {
        return this.files.length > 1
            ? this.$t('选中的 {0} 项', this.files.length)
            : (this.files[0]?.name || '')
    }
    get previewText() { return this.files.map(f => f.name).join('、') }

    show(adapter: ExplorerAdapter, target: FileInfo | FileInfo[]) {
        this.adapter = adapter
        this.files = Array.isArray(target) ? target : [target]
        this.isOpen = true
    }

    async handleConfirm() {
        if (this.loading || this.files.length === 0 || !this.adapter) {
            return
        }
        this.loading = true
        try {
            for (let i = 0; i < this.files.length; i += 5) {
                const batch = this.files.slice(i, i + 5)
                await Promise.all(batch.map(f => this.adapter?.remove(f.path, f.isDir)))
            }
            this.$emit('success')
            this.isOpen = false
        } finally {
            this.loading = false
        }
    }
}

export default toNative(DeleteModal)
</script>

<template>
  <BaseModal
    v-model="isOpen"
    :title="$t('确认删除')"
    :loading="loading"
    confirm-class="btn-danger"
    max-width-class="max-w-lg"
    :confirm-disabled="files.length === 0"
    @confirm="handleConfirm"
  >
    <div class="text-center">
      <div class="empty-state-icon bg-red-100 mx-auto">
        <i class="fas fa-trash text-3xl text-red-500" aria-hidden="true"></i>
      </div>
      <p class="text-lg text-slate-700 break-words">
        {{ $t('确定要删除') }} <strong class="text-slate-900">{{ targetText }}</strong> {{ $t('吗？') }}
      </p>
      <p class="text-sm text-red-600 mt-3">
        <i class="fas fa-triangle-exclamation mr-1" aria-hidden="true"></i>
        <span v-if="hasDir">{{ $t('包含目录，目录及其内容将被删除；') }}</span>
        {{ $t('此操作不可恢复！') }}
      </p>
    </div>
    <p v-if="files.length > 1" class="detail-value-mono mt-4">{{ previewText }}</p>
    <template #confirm-text>{{ $t('确认删除') }}</template>
  </BaseModal>
</template>
