<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import api from '@/service/api'
import type { SwarmServiceInfo } from '@/service/types'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class ServiceScaleModal extends Vue {
    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    service: SwarmServiceInfo | null = null
    replicas = 1

    // ─── 方法 ───
    show(svc: SwarmServiceInfo) {
        this.service = svc
        this.replicas = svc.replicas ?? 1
        this.isOpen = true
    }

    async handleConfirm() {
        if (this.modalLoading || !this.service) {
            return
        }
        this.modalLoading = true
        try {
            await api.swarmServiceAction(this.service.id, 'scale', this.replicas)
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(ServiceScaleModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('服务扩缩容')" :loading="modalLoading" confirm-class="btn-emerald" @confirm="handleConfirm">
    <div v-if="service" class="space-y-4">
      <div>
        <label class="form-label">{{ $t('服务') }}</label>
        <div class="detail-value text-slate-600">{{ service.name }}</div>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('目标副本数') }}</span>
          <input v-model.number="replicas" type="number" min="0" max="100" class="input" />
        </label>
        <p class="form-help">{{ $t('当前运行中副本：') }} {{ service.runningTasks }}  /  {{ service.replicas }}</p>
      </div>
    </div>

    <template #confirm-text>{{ $t('扩缩容') }}</template>
  </BaseModal>
</template>
