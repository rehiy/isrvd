<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import api from '@/service/api'
import type { SwarmServiceInfo } from '@/service/types'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class ServiceScaleModal extends Vue {
    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    service: SwarmServiceInfo | null = null
    replicas: number | '' = 1

    // ─── 方法 ───
    show(svc: SwarmServiceInfo) {
        this.service = svc
        this.replicas = svc.replicas ?? 1
        this.isOpen = true
    }

    async handleConfirm() {
        const replicas = this.replicas
        if (this.modalLoading || !this.service || typeof replicas !== 'number' || !Number.isSafeInteger(replicas) || replicas < 0) {
            return
        }
        this.modalLoading = true
        try {
            await api.swarmServiceAction(this.service.id, 'scale', replicas)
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
  <BaseModal v-model="isOpen" :title="$t('服务扩缩容')" :loading="modalLoading" :confirm-form="formId" confirm-class="btn-indigo">
    <form v-if="service" :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="form-label">{{ $t('服务') }}</label>
        <div class="detail-value text-slate-600">{{ service.name }}</div>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('目标副本数') }}</span>
          <input v-model.number="replicas" type="number" min="0" :max="Number.MAX_SAFE_INTEGER" step="1" required class="input" />
        </label>
        <p class="form-help">{{ $t('当前运行中副本：') }} {{ service.runningTasks }}  /  {{ service.replicas }}</p>
      </div>
    </form>

    <template #confirm-text>{{ $t('扩缩容') }}</template>
  </BaseModal>
</template>
