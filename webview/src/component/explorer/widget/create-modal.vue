<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import CodeEditor from '@/component/code-editor.vue'
import BaseModal from '@/component/modal.vue'

import type { ExplorerAdapter } from '../types'

@Component({
    expose: ['show'],
    emits: ['success'],
    components: { BaseModal, CodeEditor },
})
class CreateModal extends Vue {
    @Setup(useId) readonly formId!: string

    isOpen = false
    loading = false
    adapter: ExplorerAdapter | null = null
    currentPath = '/'
    formData = { name: '', content: '' }

    show(adapter: ExplorerAdapter, currentPath: string) {
        this.adapter = adapter
        this.currentPath = currentPath
        this.formData = { name: '', content: '' }
        this.isOpen = true
    }

    async handleConfirm() {
        if (this.loading || !this.formData.name.trim() || !this.adapter) {
            return
        }
        this.loading = true
        try {
            const path = this.currentPath.replace(/\/+$/, '') + '/' + this.formData.name.trim()
            await this.adapter.createFile?.(path, this.formData.content)
            this.$emit('success')
            this.isOpen = false
        } finally {
            this.loading = false
        }
    }
}

export default toNative(CreateModal)
</script>

<template>
  <BaseModal
    v-model="isOpen"
    :title="$t('新建文件')"
    :loading="loading"
    :confirm-disabled="!formData.name.trim()"
    :confirm-form="formId"
  >
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label for="fmCreateName" class="form-label">{{ $t('文件名称') }}</label>
        <div class="relative">
          <div class="absolute inset-y-0 left-0 pl-4 flex items-center pointer-events-none">
            <i class="fas fa-file text-slate-400"></i>
          </div>
          <input
            id="fmCreateName"
            v-model="formData.name"
            type="text"
            :disabled="loading"
            required
            autofocus
            class="input pl-11"
            :placeholder="$t('请输入文件名称')"
          >
        </div>
      </div>
      <div>
        <label class="form-label">{{ $t('文件内容') }}</label>
        <CodeEditor v-model="formData.content" :filename="formData.name" :disabled="loading" :placeholder="$t('请输入文件内容...')" />
      </div>
    </form>
    <template #confirm-text>{{ $t('新建') }}</template>
  </BaseModal>
</template>
