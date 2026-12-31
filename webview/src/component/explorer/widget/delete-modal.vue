<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { runInBatches } from '@/helper/batch'

import BaseModal from '@/component/modal.vue'

import type { FileInfo, ExplorerAdapter } from '../types'

@Component({
    expose: ['show'],
    emits: ['success'],
    components: { BaseModal },
})
class DeleteModal extends Vue {
    isOpen = false
    modalLoading = false
    adapter: ExplorerAdapter | null = null
    files: FileInfo[] = []

    // 待删除项中是否包含目录
    get hasDir() { return this.files.some(f => f.isDir) }
    // 删除对象的说明
    get targetText() {
        return this.files.length > 1
            ? this.$t('选中的 {0} 项', this.files.length)
            : (this.files[0]?.name || '')
    }
    // 待删除的文件名列表
    get previewText() { return this.files.map(f => f.name).join('、') }

    // 打开弹窗，支持单个或多个文件
    show(adapter: ExplorerAdapter, target: FileInfo | FileInfo[]) {
        this.adapter = adapter
        this.files = Array.isArray(target) ? target : [target]
        this.isOpen = true
    }

    // 分批删除文件
    async handleConfirm() {
        if (this.modalLoading || this.files.length === 0 || !this.adapter) {
            return
        }
        this.modalLoading = true
        try {
            const adapter = this.adapter
            await runInBatches(this.files, 5, f => adapter.remove(f.path, f.isDir))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(DeleteModal)
</script>

<template>
  <BaseModal
    v-model="isOpen"
    :title="$t('确认删除')"
    :loading="modalLoading"
    confirm-class="btn-danger"
    footer-note-tone="danger"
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
    </div>
    <p v-if="files.length > 1" class="detail-value-mono mt-4">{{ previewText }}</p>
    <template #footer-note>
      <p>
        <span v-if="hasDir">{{ $t('包含目录，目录及其内容将被删除；') }}</span>
        {{ $t('此操作不可恢复') }}
      </p>
    </template>
    <template #confirm-text>{{ $t('确认删除') }}</template>
  </BaseModal>
</template>
