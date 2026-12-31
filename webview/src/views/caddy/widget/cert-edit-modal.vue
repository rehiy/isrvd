<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CaddyCert, CaddyCertSource } from '@/service/types'

import BaseModal from '@/component/modal.vue'

interface CaddyCertSourceCard {
    value: CaddyCertSource
    title: string
    desc: string
    icon: string
}

// 可选的证书来源
const SOURCE_CARDS: CaddyCertSourceCard[] = [
    { value: 'file', title: '磁盘文件', desc: '从本地磁盘路径加载证书和私钥文件', icon: 'fa-file-shield' },
    { value: 'pem', title: '内联 PEM', desc: '直接将证书和私钥的 PEM 内容写入配置', icon: 'fa-key' },
    { value: 'automate', title: '自动签发', desc: '由 Caddy 通过 ACME 协议自动申请和续签证书', icon: 'fa-bolt' }
]

// 表单初始值
const defaultFormData = () => ({
    source: 'file' as CaddyCertSource,
    certificate: '',
    keyContent: '',
    tags: '',
    format: '',
    subject: ''
})

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class CertEditModal extends Vue {
    portal = usePortal()

    isOpen = false
    modalLoading = false
    isEditMode = false
    editingKey = ''

    formData = defaultFormData()

    readonly sourceCards = SOURCE_CARDS

    // 关闭时清除私钥
    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.formData.keyContent = ''
        }
    }

    // 来源卡片的样式
    sourceCardClass(item: CaddyCertSourceCard) {
        const active = this.formData.source === item.value
        // 编辑模式不允许切换 source（避免跨数组删改混乱）
        if (this.isEditMode && !active) {
            return 'option-card option-card-disabled'
        }
        return `option-card ${active ? 'border-cyan-300 bg-cyan-50 text-cyan-700' : 'option-card-inactive'}`
    }

    // 来源卡片图标的样式
    sourceCardIconClass(item: CaddyCertSourceCard) {
        const active = this.formData.source === item.value
        return `option-card-icon ${active ? 'bg-cyan-100' : 'bg-slate-100'}`
    }

    // 切换证书来源，编辑时不可修改
    setSource(source: CaddyCertSource) {
        if (this.isEditMode) {
            return
        }
        this.formData.source = source
    }

    // 打开证书弹窗，未传证书时为新建。
    show(cert: CaddyCert | null) {
        Object.assign(this.formData, defaultFormData())
        if (cert) {
            this.isEditMode = true
            this.editingKey = cert.key || ''
            this.formData.source = cert.source
            this.formData.certificate = cert.certificate || ''
            this.formData.tags = (cert.tags || []).join(', ')
            this.formData.format = cert.format || ''
            this.formData.subject = cert.subject || ''
        } else {
            this.isEditMode = false
            this.editingKey = ''
        }
        this.isOpen = true
    }

    // 按证书来源校验并构造请求，校验失败时提示并返回 null。
    buildPayload(): CaddyCert | null {
        const f = this.formData
        const tags = f.tags.split(/[,\s]+/).map(s => s.trim()).filter(Boolean)
        const cert: CaddyCert = { source: f.source }

        switch (f.source) {
            case 'file':
                if (!f.certificate.trim()) {
                    this.portal.showNotification('error', this.$t('请填写证书文件路径'))
                    return null
                }
                if (!this.isEditMode && !f.keyContent.trim()) {
                    this.portal.showNotification('error', this.$t('请填写私钥文件路径'))
                    return null
                }
                cert.certificate = f.certificate.trim()
                if (f.keyContent.trim()) {
                    cert.keyContent = f.keyContent.trim()
                }
                if (tags.length) {
                    cert.tags = tags
                }
                if (f.format.trim()) {
                    cert.format = f.format.trim()
                }
                break
            case 'pem':
                if (!f.certificate.trim()) {
                    this.portal.showNotification('error', this.$t('请填写证书 PEM 内容'))
                    return null
                }
                if (!this.isEditMode && !f.keyContent.trim()) {
                    this.portal.showNotification('error', this.$t('请填写私钥 PEM 内容'))
                    return null
                }
                cert.certificate = f.certificate
                if (f.keyContent.trim()) {
                    cert.keyContent = f.keyContent
                }
                if (tags.length) {
                    cert.tags = tags
                }
                break
            case 'automate':
                if (!f.subject.trim()) {
                    this.portal.showNotification('error', this.$t('请填写需要自动签发的主机名'))
                    return null
                }
                cert.subject = f.subject.trim()
                break
        }
        return cert
    }

    // 创建或更新证书。
    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        const payload = this.buildPayload()
        if (!payload) {
            return
        }

        this.modalLoading = true
        try {
            if (this.isEditMode) {
                await api.caddyCertUpdate(this.editingKey, payload)
                this.portal.showNotification('success', this.$t('证书更新成功'))
            } else {
                await api.caddyCertCreate(payload)
                this.portal.showNotification('success', this.$t('证书创建成功'))
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(CertEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="isEditMode ? $t('编辑证书') : $t('新建证书')" :loading="modalLoading" confirm-class="btn-cyan" @confirm="handleConfirm">
    <div class="space-y-4">
      <!-- 来源选择：mode cards，直接平铺 -->
      <div>
        <h2 class="section-title">{{ $t('证书来源') }}</h2>
        <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
          <button v-for="item in sourceCards" :key="item.value" type="button" :class="sourceCardClass(item)" :disabled="isEditMode && formData.source !== item.value" @click="setSource(item.value)">
            <div class="flex items-center gap-2 mb-1">
              <div :class="sourceCardIconClass(item)"><i class="fas text-sm" :class="item.icon"></i></div>
              <span class="text-sm font-semibold">{{ $t(item.title) }}</span>
            </div>
            <div class="text-xs opacity-80 leading-5">{{ $t(item.desc) }}</div>
          </button>
        </div>
        <p v-if="isEditMode" class="form-help"><i class="fas fa-circle-info mr-1"></i>{{ $t('编辑时不允许切换证书来源类型') }}</p>
      </div>

      <!-- file -->
      <div v-if="formData.source === 'file'" class="space-y-4">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('证书路径') }} <span class="text-red-500">*</span></span>
            <input v-model="formData.certificate" type="text" class="input font-mono text-sm" :placeholder="$t('请输入证书路径')" />
          </label>
          <p class="form-help">{{ $t('证书文件绝对路径，例如：/etc/caddy/cert.pem') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">
              {{ $t('私钥路径') }} <span v-if="!isEditMode" class="text-red-500">*</span>
            </span>
            <input v-model="formData.keyContent" type="text" autocomplete="new-password" class="input font-mono text-sm" />
          </label>
          <p class="form-help">{{ isEditMode ? $t('响应不返回私钥；编辑时留空表示保持原值') : $t('私钥文件绝对路径，例如：/etc/caddy/key.pem') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('格式') }}</span>
            <input v-model="formData.format" type="text" class="input" />
          </label>
          <p class="form-help">{{ $t('证书格式，留空使用默认 PEM') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('标签') }}</span>
            <input v-model="formData.tags" type="text" class="input" />
          </label>
          <p class="form-help">{{ $t('可选') }} · {{ $t('多个标签用逗号分隔，例如：example,prod') }}</p>
        </div>
      </div>

      <!-- pem -->
      <div v-else-if="formData.source === 'pem'" class="space-y-4">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('证书 PEM') }} <span class="text-red-500">*</span></span>
            <textarea v-model="formData.certificate" rows="6" class="input font-mono text-xs leading-5" :placeholder="$t('请输入证书 PEM 内容')"></textarea>
          </label>
          <p class="form-help">{{ $t('格式：-----BEGIN CERTIFICATE----- ... -----END CERTIFICATE-----') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('私钥 PEM') }} <span v-if="!isEditMode" class="text-red-500">*</span></span>
            <textarea v-model="formData.keyContent" rows="6" class="input font-mono text-xs leading-5" autocomplete="new-password" autocapitalize="off" :spellcheck="false" :placeholder="isEditMode ? $t('留空则保持不变') : $t('请输入私钥 PEM 内容')"></textarea>
          </label>
          <p class="form-help">{{ isEditMode ? $t('响应不返回私钥；编辑时留空表示保持原值') : $t('格式：-----BEGIN PRIVATE KEY----- ... -----END PRIVATE KEY-----') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('标签') }}</span>
            <input v-model="formData.tags" type="text" class="input" />
          </label>
          <p class="form-help">{{ $t('可选') }} · {{ $t('多个标签用逗号分隔，例如：example,prod') }}</p>
        </div>
      </div>

      <!-- automate -->
      <div v-else-if="formData.source === 'automate'" class="space-y-4">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('主机名') }} <span class="text-red-500">*</span></span>
            <input v-model="formData.subject" type="text" class="input font-mono text-sm" :placeholder="$t('请输入主机名')" />
          </label>
          <p class="form-help">{{ $t('Caddy 将通过 ACME 自动为该主机申请并续期证书，例如：example.com') }}</p>
        </div>
      </div>
    </div>

    <template #confirm-text>
      {{ isEditMode ? $t('保存') : $t('新建') }}
    </template>
  </BaseModal>
</template>
