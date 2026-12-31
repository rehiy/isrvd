<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import { getPreviewMimeType, getPreviewType } from '@/helper/file'
import type { PreviewFileType } from '@/helper/file'

import BaseModal from '@/component/modal.vue'
import PageState from '@/component/page-state.vue'

import type { FileInfo, ExplorerAdapter } from '../types'

@Component({
    expose: ['show'],
    components: { BaseModal, PageState },
})
class PreviewModal extends Vue {
    portal = usePortal()

    isOpen = false
    filename = ''
    previewUrl = ''
    previewType: PreviewFileType = ''
    mimeType = ''
    loading = false
    error = ''

    // 关闭后停止加载并清空内容
    @Watch('isOpen')
    onOpenChange(value: boolean) {
        if (!value) {
            this.resetPreview()
        }
    }

    // 打开弹窗并加载预览
    show(adapter: ExplorerAdapter, file: FileInfo) {
        this.resetPreview()
        this.filename = file.name
        this.previewType = getPreviewType(file.name)
        this.mimeType = getPreviewMimeType(file.name)
        this.error = ''
        // PDF 不依赖 load 事件，直接不显示 loading
        this.loading = this.previewType !== 'pdf'
        this.previewUrl = adapter.previewUrl?.(file.path, this.portal.token || '', true) ?? ''
        this.isOpen = true
    }

    // 关闭弹窗并清空预览
    close() {
        this.isOpen = false
        this.resetPreview()
    }

    // 预览内容加载完成
    handleLoaded() { this.loading = false }
    // 预览内容加载失败
    handleError() {
        this.loading = false
        this.error = this.$t('文件加载失败')
    }

    // 清空预览状态
    resetPreview() {
        this.previewUrl = ''
        this.previewType = ''
        this.mimeType = ''
        this.loading = false
        this.error = ''
    }
}

export default toNative(PreviewModal)
</script>

<template>
  <BaseModal
    v-model="isOpen"
    :title="$t('预览: ') + filename"
    :show-confirm="false"
    :body-class="previewType === 'pdf' ? 'flex flex-col p-0 overflow-hidden' : undefined"
    @cancel="close"
  >
    <PageState v-if="loading" embedded loading />

    <div v-if="error" class="empty-state">
      <div class="empty-state-icon bg-red-100">
        <i class="fas fa-circle-exclamation text-4xl text-red-400"></i>
      </div>
      <span class="text-sm text-red-500">{{ error }}</span>
    </div>

    <img
      v-if="previewUrl && previewType === 'image' && !error"
      v-show="!loading"
      :src="previewUrl"
      :alt="filename"
      class="max-h-[calc(100vh-12rem)] max-w-full object-contain rounded-lg shadow-sm select-none"
      draggable="false"
      @load="handleLoaded"
      @error="handleError"
    />

    <audio
      v-if="previewUrl && previewType === 'audio' && !error"
      v-show="!loading"
      class="w-full"
      controls
      preload="metadata"
      @loadedmetadata="handleLoaded"
      @error="handleError"
    >
      <source :src="previewUrl" :type="mimeType" />
    </audio>

    <video
      v-if="previewUrl && previewType === 'video' && !error"
      v-show="!loading"
      class="max-h-[calc(100vh-12rem)] max-w-full rounded-lg terminal-surface shadow-sm"
      controls
      preload="metadata"
      @loadedmetadata="handleLoaded"
      @error="handleError"
    >
      <source :src="previewUrl" :type="mimeType" />
    </video>

    <object
      v-else-if="previewUrl && previewType === 'pdf'"
      :data="previewUrl"
      type="application/pdf"
      class="w-full min-h-0 border-0 h-[calc(100vh-10rem)]"
    >
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-file-pdf text-4xl text-slate-400"></i>
        </div>
        <span class="text-sm text-slate-500">{{ $t('浏览器不支持 PDF 预览') }}</span>
        <a :href="previewUrl" target="_blank" class="text-sm text-blue-500 hover:underline mt-2">{{ $t('在新标签页打开') }}</a>
      </div>
    </object>
  </BaseModal>
</template>
