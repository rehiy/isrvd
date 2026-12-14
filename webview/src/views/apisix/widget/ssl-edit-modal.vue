<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixSSL, ApisixSSLCreate, ApisixSSLUpdate } from '@/service/types'

import BaseModal from '@/component/modal.vue'
import ToggleCard from '@/component/toggle-card.vue'

const defaultFormData = () => ({
    id: '',
    snisText: '',
    cert: '',
    key: '',
    status: 1
})

@Component({
    expose: ['show'],
    components: { BaseModal, ToggleCard },
    emits: ['success']
})
class SSLEditModal extends Vue {
    portal = usePortal()
    isOpen = false
    modalLoading = false
    isEditMode = false
    keyVisible = false
    formData = defaultFormData()

    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.formData.key = ''
            this.keyVisible = false
        }
    }

    resetForm() {
        this.formData = defaultFormData()
    }

    async show(ssl: ApisixSSL | null = null) {
        this.keyVisible = false
        if (ssl) {
            this.isEditMode = true
            this.formData = {
                id: ssl.id || '',
                snisText: (ssl.snis || []).join('\n'),
                cert: '',
                key: '',
                status: ssl.status ?? 1
            }
        } else {
            this.isEditMode = false
            this.resetForm()
        }
        this.isOpen = true
    }

    parseSnis() {
        return this.formData.snisText
            .split(/[\n,]/)
            .map(item => item.trim())
            .filter(Boolean)
    }

    buildPayload(): ApisixSSLCreate | ApisixSSLUpdate {
        const payload: ApisixSSLCreate = {
            snis: this.parseSnis(),
            status: Number(this.formData.status)
        }
        if (this.formData.cert.trim()) {
            payload.cert = this.formData.cert.trim()
        }
        if (this.formData.key.trim()) {
            payload.key = this.formData.key.trim()
        }
        return payload
    }

    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        const snis = this.parseSnis()
        if (snis.length === 0) {
            this.portal.showNotification('error', this.$t('至少需要填写一个 SNI 域名'))
            return
        }
        if (!this.isEditMode && !this.formData.cert.trim()) {
            this.portal.showNotification('error', this.$t('证书内容不能为空'))
            return
        }
        if (!this.isEditMode && !this.formData.key.trim()) {
            this.portal.showNotification('error', this.$t('私钥内容不能为空'))
            return
        }

        this.modalLoading = true
        try {
            const payload = this.buildPayload()
            if (this.isEditMode) {
                await api.apisixSSLUpdate(this.formData.id, payload)
            } else {
                await api.apisixSSLCreate(payload)
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(SSLEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="isEditMode ? $t('编辑证书') : $t('新建证书')" :loading="modalLoading" confirm-class="btn-cyan" @confirm="handleConfirm">
    <div class="space-y-4">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('SNI 域名') }} <span class="text-red-500">*</span></span>
          <textarea v-model="formData.snisText" rows="3" class="input font-mono"></textarea>
        </label>
        <p class="form-help">{{ $t('每行一个域名，也支持英文逗号分隔和通配符，例如：example.com 或 *.example.com') }}</p>
      </div>

      <div>
        <label class="block">
          <span class="form-label">{{ $t('证书内容') }} <span v-if="!isEditMode" class="text-red-500">*</span></span>
          <textarea v-model="formData.cert" rows="8" class="input font-mono text-xs" autocomplete="new-password"></textarea>
        </label>
        <p class="form-help">{{ $t('PEM 格式证书，以 -----BEGIN CERTIFICATE----- 开头。编辑时留空表示不修改当前证书。') }}</p>
      </div>

      <div>
        <div class="flex items-center justify-between gap-2 mb-1">
          <label class="form-label !mb-0">{{ $t('私钥内容') }} <span v-if="!isEditMode" class="text-red-500">*</span></label>
          <button type="button" class="btn-icon btn-icon-slate" :title="keyVisible ? $t('隐藏私钥') : $t('显示私钥')" :aria-label="keyVisible ? $t('隐藏私钥') : $t('显示私钥')" :aria-pressed="keyVisible" @click="keyVisible = !keyVisible">
            <i class="fas" :class="keyVisible ? 'fa-eye-slash' : 'fa-eye'"></i>
          </button>
        </div>
        <textarea v-model="formData.key" rows="8" class="input font-mono text-xs" :class="{ 'secret-masked': !keyVisible }" :placeholder="isEditMode ? $t('留空则保持不变') : undefined" autocomplete="new-password" autocapitalize="off" :spellcheck="false" :aria-label="$t('私钥内容')"></textarea>
        <p class="form-help">{{ $t('PEM 格式私钥，以 -----BEGIN PRIVATE KEY----- 开头。编辑时留空表示不修改当前私钥。') }}</p>
      </div>

      <ToggleCard :model-value="formData.status === 1" :label="$t('状态')" :desc="$t('启用后证书生效')" @update:model-value="(v: boolean) => formData.status = v ? 1 : 0" />
    </div>

    <template #confirm-text>
      {{ isEditMode ? $t('保存') : $t('新建') }}
    </template>
  </BaseModal>
</template>
