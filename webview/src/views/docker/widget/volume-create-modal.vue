<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class VolumeCreateModal extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    formData = { name: '', driver: 'local' }

    // ─── 方法 ───
    show() {
        this.formData = { name: '', driver: 'local' }
        this.isOpen = true
    }

    async handleConfirm() {
        if (!this.formData.name.trim()) {
            return
        }
        this.modalLoading = true
        try {
            await api.dockerVolumeCreate(this.formData)
            this.portal.showNotification('success', this.$t('数据卷创建成功'))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(VolumeCreateModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('新建数据卷')" :loading="modalLoading" confirm-class="btn-amber" @confirm="handleConfirm">
    <form class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('卷名称') }}</span>
          <input v-model="formData.name" type="text" :placeholder="$t('请输入数据卷名称')" required class="input" />
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('驱动类型') }}</span>
          <select v-model="formData.driver" class="input">
            <option value="local">{{ $t('local (本地)') }}</option>
          </select>
        </label>
      </div>
    </form>

    <template #confirm-text>{{ $t('新建') }}</template>
  </BaseModal>
</template>
