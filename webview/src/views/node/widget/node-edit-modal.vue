<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { NodeInfo } from '@/service/types'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class NodeEditModal extends Vue {
    portal = usePortal()
    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    editId = ''
    name = ''

    // ─── 方法 ───
    // 打开弹窗
    show(node: NodeInfo) {
        this.editId = node.id
        this.name = node.name
        this.isOpen = true
    }

    // 保存节点名称。
    async handleConfirm() {
        const name = this.name.trim()
        if (this.modalLoading || !name) {
            return
        }

        this.modalLoading = true
        try {
            await api.nodeUpdate(this.editId, { name })
            this.portal.showNotification('success', this.$t('节点已重命名'))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(NodeEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('重命名节点')" :loading="modalLoading" :confirm-disabled="!name.trim()" :confirm-form="formId" confirm-class="btn-orange">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('节点名称') }} <span class="text-red-500">*</span></span>
          <input v-model="name" type="text" maxlength="64" :placeholder="$t('请输入节点名称')" required class="input" />
        </label>
        <p class="form-help">{{ $t('1–64 个字符，仅用于在界面中区分节点') }}</p>
      </div>
    </form>

    <template #confirm-text>{{ $t('保存') }}</template>
  </BaseModal>
</template>
