<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { RemoteCredentialInfo, RemoteCredentialUpsert } from '@/service/types'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class CredentialEditModal extends Vue {
    portal = usePortal()
    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    editId = ''
    formData: RemoteCredentialUpsert = { name: '', description: '', user: '', password: '', privateKey: '' }

    // ─── 计算属性 ───
    // 是否为编辑模式
    get isEdit() {
        return this.editId !== ''
    }

    // 弹窗标题
    get title() {
        return this.isEdit ? this.$t('编辑凭据') : this.$t('添加凭据')
    }

    // ─── 方法 ───
    // 打开弹窗，传入凭据时为编辑
    show(cred: RemoteCredentialInfo | null = null) {
        if (this.modalLoading) {
            return
        }
        this.editId = cred?.id ?? ''
        this.formData = {
            protocol: cred?.protocol || 'ssh', domain: cred?.domain || '',
            name: cred?.name ?? '', description: cred?.description ?? '', user: cred?.user ?? '',
            password: '', privateKey: '',
        }
        this.isOpen = true
    }

    onProtocolChange() {
        this.formData.domain = this.formData.privateKey = this.formData.password = ''
        if (this.formData.protocol === 'vnc') {
            this.formData.user = ''
        }
    }

    // 创建或更新凭据。
    async handleConfirm() {
        if (this.modalLoading || !this.formData.name?.trim() || (this.formData.protocol !== 'vnc' && !this.formData.user?.trim())) {
            return
        }
        this.modalLoading = true
        try {
            if (this.isEdit) {
                await api.remoteCredentialUpdate(this.editId, this.formData)
                this.portal.showNotification('success', this.$t('凭据更新成功'))
            } else {
                await api.remoteCredentialCreate(this.formData)
                this.portal.showNotification('success', this.$t('凭据添加成功'))
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(CredentialEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="title" :loading="modalLoading" :confirm-form="formId" confirm-class="btn-purple">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <label class="block">
        <span class="form-label">{{ $t('协议') }}</span>
        <select v-model="formData.protocol" class="input" :disabled="isEdit" @change="onProtocolChange()">
          <option value="ssh">SSH</option>
          <option value="rdp">RDP</option>
          <option value="vnc">VNC</option>
        </select>
      </label>
      <label v-if="formData.protocol === 'rdp'" class="block">
        <span class="form-label">{{ $t('域（可选）') }}</span>
        <input v-model.trim="formData.domain" class="input" />
      </label>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('凭据名称') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.name" type="text" :placeholder="$t('请输入凭据名称')" required class="input" />
        </label>
        <p class="form-help">{{ $t('便于识别的名称，如 "生产环境密钥"') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <input v-model="formData.description" type="text" :placeholder="$t('请输入凭据描述')" class="input" />
        </label>
        <p class="form-help">{{ $t('可选') }}</p>
      </div>
      <div v-if="formData.protocol !== 'vnc'">
        <label class="block">
          <span class="form-label">{{ $t('用户名') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.user" type="text" :placeholder="$t('请输入用户名')" required class="input" autocomplete="off" />
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('密码') }}</span>
          <input v-model="formData.password" :maxlength="formData.protocol === 'vnc' ? 8 : undefined" :required="!isEdit && formData.protocol !== 'ssh'" type="password" :placeholder="isEdit ? $t('留空则保持不变') : $t('请输入登录密码')" class="input" autocomplete="new-password" />
        </label>
        <p v-if="formData.protocol === 'ssh'" class="form-help">{{ $t('与私钥二选一') }}</p>
      </div>
      <div v-if="formData.protocol === 'ssh'">
        <label class="block">
          <span class="form-label">{{ $t('SSH 私钥') }}</span>
          <textarea
            v-model="formData.privateKey"
            rows="5"
            :placeholder="isEdit ? $t('留空则保持不变') : $t('请输入 SSH 私钥')"
            class="input font-mono text-xs"
            autocomplete="new-password"
            autocapitalize="off"
            :spellcheck="false"
          />
        </label>
        <p class="form-help">{{ $t('PEM 格式私钥，设置后优先使用私钥认证') }}</p>
      </div>
    </form>

    <template #confirm-text>{{ isEdit ? $t('保存') : $t('添加') }}</template>
  </BaseModal>
</template>
