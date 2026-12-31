<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import CodeEditor from '@/component/coder'
import BaseModal from '@/component/modal.vue'

import type { ExplorerAdapter, FileInfo } from '../types'

@Component({
    expose: ['show'],
    emits: ['success'],
    components: { BaseModal, CodeEditor },
})
class ModifyModal extends Vue {
    portal = usePortal()

    isOpen = false
    modalLoading = false
    saving = false
    loadGeneration = 0
    adapter: ExplorerAdapter | null = null
    formData = { filename: '', content: '', path: '' }

    // 打开编辑弹窗并读取文件内容，读取失败则关闭。
    async show(adapter: ExplorerAdapter, file: FileInfo) {
        if (this.saving) {
            return
        }
        const generation = ++this.loadGeneration
        this.adapter = adapter
        this.formData.path = file.path
        this.formData.filename = file.name
        this.formData.content = ''
        this.isOpen = true
        this.modalLoading = true
        try {
            const content = await adapter.readFile(file.path)
            if (generation === this.loadGeneration && this.isOpen) {
                this.formData.content = content
            }
        } catch {
            if (generation === this.loadGeneration) {
                this.isOpen = false
            }
        } finally {
            if (generation === this.loadGeneration) {
                this.modalLoading = false
            }
        }
    }

    // 关闭时作废未完成的读取
    handleCancel() {
        this.loadGeneration++
        this.modalLoading = false
    }

    // 将编辑内容写回文件。
    async handleConfirm() {
        if (this.modalLoading || !this.isOpen || !this.adapter) {
            return
        }
        this.modalLoading = true
        this.saving = true
        try {
            await this.adapter.writeFile(this.formData.path, this.formData.content)
            this.portal.showNotification('success', this.$t('文件保存成功'))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
            this.saving = false
        }
    }
}

export default toNative(ModifyModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('编辑: ') + formData.filename" :loading="modalLoading" :confirm-loading="saving" @confirm="handleConfirm" @cancel="handleCancel">
    <CodeEditor v-model="formData.content" :filename="formData.filename" height="60vh" :disabled="modalLoading" />
    <template #confirm-text>{{ $t('保存') }}</template>
  </BaseModal>
</template>
