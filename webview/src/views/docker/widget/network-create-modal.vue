<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class NetworkCreateModal extends Vue {
    portal = usePortal()

    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    formData = { name: '', driver: 'bridge', subnet: '' }

    // ─── 方法 ───
    // 打开弹窗
    show() {
        this.formData = { name: '', driver: 'bridge', subnet: '' }
        this.isOpen = true
    }

    // 创建网络
    async handleConfirm() {
        if (this.modalLoading || !this.formData.name?.trim()) {
            return
        }
        this.modalLoading = true
        try {
            await api.dockerNetworkCreate(this.formData)
            this.portal.showNotification('success', this.$t('网络创建成功'))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }}

export default toNative(NetworkCreateModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('新建网络')" :loading="modalLoading" confirm-class="btn-purple" :confirm-form="formId">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('网络名称') }}</span>
          <input v-model="formData.name" type="text" :placeholder="$t('请输入网络名称')" required class="input" />
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('驱动类型') }}</span>
          <select v-model="formData.driver" class="input">
            <option value="bridge">{{ $t('bridge (桥接)') }}</option>
            <option value="host">{{ $t('host (主机)') }}</option>
            <option value="overlay">{{ $t('overlay (覆盖)') }}</option>
            <option value="macvlan">macvlan</option>
          </select>
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('子网 CIDR') }}</span>
          <input v-model="formData.subnet" type="text" :placeholder="$t('请输入子网 CIDR')" class="input" />
        </label>
        <p class="form-help">{{ $t('可选') }}</p>
      </div>
    </form>

    <template #confirm-text>{{ $t('新建') }}</template>
  </BaseModal>
</template>
