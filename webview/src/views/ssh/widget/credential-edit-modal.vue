<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { SSHCredentialInfo, SSHCredentialUpsert } from '@/service/types'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class CredentialEditModal extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    editId = ''
    formData: SSHCredentialUpsert = { name: '', description: '', user: '', password: '', privateKey: '' }

    // ─── 计算属性 ───
    get isEdit() {
        return this.editId !== ''
    }

    get title() {
        return this.isEdit ? this.$t('编辑 SSH 凭据') : this.$t('添加 SSH 凭据')
    }

    // ─── 方法 ───
    async show(cred: SSHCredentialInfo | null = null) {
        if (cred) {
            this.editId = cred.id
            this.formData = { name: cred.name, description: cred.description, user: cred.user, password: '', privateKey: '' }
            this.isOpen = true
            this.modalLoading = true
            try {
                const res = await api.sshCredentialInspect(cred.id)
                const detail = res.payload
                if (!detail) {
                    throw new Error('凭据详情为空')
                }
                this.formData = {
                    name: detail.name,
                    description: detail.description,
                    user: detail.user,
                    password: detail.password || '',
                    privateKey: detail.privateKey || '',
                }
            } finally {
                this.modalLoading = false
            }
            return
        }

        this.editId = ''
        this.formData = { name: '', description: '', user: '', password: '', privateKey: '' }
        this.isOpen = true
    }

    async handleConfirm() {
        if (!this.formData.name?.trim() || !this.formData.user?.trim()) {
            return
        }
        this.modalLoading = true
        try {
            if (this.isEdit) {
                await api.sshCredentialUpdate(this.editId, this.formData)
                this.portal.showNotification('success', this.$t('凭据更新成功'))
            } else {
                await api.sshCredentialCreate(this.formData)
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
  <BaseModal v-model="isOpen" :title="title" :loading="modalLoading" confirm-class="btn-purple" @confirm="handleConfirm">
    <form class="space-y-4" @submit.prevent="handleConfirm">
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
      <div>
        <label class="block">
          <span class="form-label">{{ $t('用户名') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.user" type="text" :placeholder="$t('请输入用户名')" required class="input" autocomplete="off" />
        </label>
        <p class="form-help">{{ $t('SSH 登录用户名') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('密码') }}</span>
          <input v-model="formData.password" type="password" :placeholder="isEdit ? $t('留空则保持不变') : $t('请输入登录密码')" class="input" autocomplete="new-password" />
        </label>
        <p class="form-help">{{ $t('与私钥二选一') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('SSH 私钥') }}</span>
          <textarea
            v-model="formData.privateKey"
            rows="5"
            :placeholder="isEdit ? $t('留空则保持不变') : $t('请输入 SSH 私钥')"
            class="input font-mono text-xs"
          />
        </label>
        <p class="form-help">{{ $t('PEM 格式私钥，设置后优先使用私钥认证') }}</p>
      </div>
    </form>

    <template #confirm-text>{{ isEdit ? $t('保存') : $t('添加') }}</template>
  </BaseModal>
</template>
