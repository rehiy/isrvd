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

    isOpen = false
    modalLoading = false
    adapter: ExplorerAdapter | null = null
    formData = { path: '', mode: '' }

    show(adapter: ExplorerAdapter, file: FileInfo) {
        this.adapter = adapter
        this.formData.path = file.path
        this.formData.mode = file.modeOctal
        this.isOpen = true
    }

    async handleConfirm() {
        if (this.modalLoading || !this.formData.mode.trim() || !this.adapter) {
            return
        }
        if (!/^[0-7]{3,4}$/.test(this.formData.mode)) {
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
  <BaseModal v-model="isOpen" :title="$t('修改权限')" :loading="modalLoading" :confirm-disabled="!formData.mode.trim()" :confirm-form="formId">
    <form :id="formId" @submit.prevent="handleConfirm">
      <div>
        <label for="fmFileMode" class="form-label">{{ $t('权限') }}</label>
        <div class="relative">
          <div class="absolute inset-y-0 left-0 pl-4 flex items-center pointer-events-none">
            <i class="fas fa-key text-slate-400"></i>
          </div>
          <input
            id="fmFileMode"
            v-model="formData.mode"
            type="text"
            :disabled="modalLoading"
            required
            :placeholder="$t('请输入文件权限')"
            class="input pl-11"
          >
        </div>
        <p class="form-help">{{ $t('三位八进制数，例如：755、644') }}</p>
        <div class="mt-3 p-4 bg-slate-50 rounded-xl border border-slate-200">
          <p class="text-sm font-medium text-slate-700 mb-2">{{ $t('常用权限:') }}</p>
          <div class="flex flex-wrap gap-2">
            <span class="badge-primary cursor-pointer" @click="formData.mode = '755'">755 - rwxr-xr-x</span>
            <span class="badge-primary cursor-pointer" @click="formData.mode = '644'">644 - rw-r--r--</span>
            <span class="badge-warning cursor-pointer" @click="formData.mode = '777'">777 - rwxrwxrwx</span>
          </div>
        </div>
      </div>
    </form>
    <template #confirm-text>{{ $t('保存') }}</template>
  </BaseModal>
</template>
