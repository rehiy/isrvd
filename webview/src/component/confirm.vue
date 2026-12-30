<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import BaseModal from '@/component/modal.vue'

const confirmTones: Record<string, { background: string; foreground: string; button: string }> = {
    blue: { background: 'bg-blue-100', foreground: 'text-blue-700', button: 'btn-blue' },
    emerald: { background: 'bg-emerald-100', foreground: 'text-emerald-700', button: 'btn-emerald' },
    amber: { background: 'bg-amber-100', foreground: 'text-amber-700', button: 'btn-amber' },
    red: { background: 'bg-red-100', foreground: 'text-red-700', button: 'btn-danger' },
    slate: { background: 'bg-slate-100', foreground: 'text-slate-700', button: 'btn-secondary' }
}
const fallbackTone = { ...confirmTones.blue, button: 'btn-primary' }

@Component({
    components: { BaseModal }
})
class ConfirmModal extends Vue {
    portal = usePortal()

    // ─── 计算属性 ───
    get messageParts() {
        return this.portal.confirm.message
            .split(/<strong(?: class="text-slate-900")?>([\s\S]*?)<\/strong>/)
            .map((text, index) => ({ text, strong: index % 2 === 1 }))
    }

    get tone() {
        const { iconColor } = this.portal.confirm
        return Object.prototype.hasOwnProperty.call(confirmTones, iconColor) ? confirmTones[iconColor] : fallbackTone
    }
}

export default toNative(ConfirmModal)
</script>

<template>
  <BaseModal
    :model-value="portal.confirm.show"
    :title="$t(portal.confirm.title)"
    :loading="portal.confirm.loading"
    :confirm-class="portal.confirm.danger ? 'btn-danger' : tone.button"
    max-width-class="max-w-lg"
    @cancel="portal.closeConfirm"
    @confirm="portal.handleConfirm"
    @update:model-value="!$event && portal.closeConfirm()"
  >
    <div class="text-center">
      <div class="empty-state-icon mx-auto" :class="tone.background">
        <i class="fas text-3xl" :class="[portal.confirm.icon, tone.foreground]" aria-hidden="true"></i>
      </div>
      <p class="text-lg text-slate-700 break-words">
        <template v-for="(part, index) in messageParts" :key="index"><strong v-if="part.strong" class="text-slate-900">{{ part.text }}</strong><template v-else>{{ part.text }}</template></template>
      </p>
    </div>

    <template v-if="portal.confirm.showIrreversibleWarning" #footer-note>
      <p class="text-red-600">
        <i class="fas fa-triangle-exclamation mr-1" aria-hidden="true"></i>
        {{ $t('此操作不可恢复') }}
      </p>
    </template>
    <template #confirm-text>
      {{ $t(portal.confirm.confirmText) }}
    </template>
  </BaseModal>
</template>
