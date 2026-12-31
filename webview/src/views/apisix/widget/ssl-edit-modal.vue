<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixSSL, ApisixSSLCreate, ApisixSSLUpdate } from '@/service/types'

import BaseModal from '@/component/modal.vue'
import ToggleCard from '@/component/toggle-card.vue'

// 表单初始值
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
    formData = defaultFormData()

    // 关闭时清除私钥
    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.formData.key = ''
        }
    }

    // 恢复表单初始值
    resetForm() {
        this.formData = defaultFormData()
    }

    // 打开证书弹窗；编辑时不回填证书和私钥。
    async show(ssl: ApisixSSL | null = null) {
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

    // 将输入拆分为域名列表
    parseSnis() {
        return this.formData.snisText
            .split(/[\n,]/)
            .map(item => item.trim())
            .filter(Boolean)
    }

    // 构造提交内容，未填写证书时保留原值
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

    // 校验并保存证书。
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
        <p class="form-help">{{ $t('PEM 格式证书，以 -----BEGIN CERTIFICATE----- 开头。编辑时留空表示不修改当前证书') }}</p>
      </div>

      <div>
        <label class="block">
          <span class="form-label">{{ $t('私钥内容') }} <span v-if="!isEditMode" class="text-red-500">*</span></span>
          <textarea v-model="formData.key" rows="8" class="input font-mono text-xs" :placeholder="isEditMode ? $t('留空则保持不变') : undefined" autocomplete="new-password" autocapitalize="off" :spellcheck="false"></textarea>
        </label>
        <p class="form-help">{{ $t('PEM 格式私钥，以 -----BEGIN PRIVATE KEY----- 开头。编辑时留空表示不修改当前私钥') }}</p>
      </div>

      <ToggleCard :model-value="formData.status === 1" :label="$t('状态')" :desc="$t('启用后证书生效')" @update:model-value="(v: boolean) => formData.status = v ? 1 : 0" />
    </div>

    <template #confirm-text>
      {{ isEditMode ? $t('保存') : $t('新建') }}
    </template>
  </BaseModal>
</template>
