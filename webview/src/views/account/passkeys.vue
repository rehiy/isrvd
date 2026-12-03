<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { PasskeyCredential } from '@/service/types'

import { registerPasskey, isWebAuthnSupported } from '@/helper/webauthn'

import BaseModal from '@/component/modal.vue'

@Component({
    components: { BaseModal }
})
class AccountPasskeys extends Vue {
    portal = usePortal()

    passkeyLoading = false
    loadFailed = false
    passkeyCredentials: Array<PasskeyCredential> = []

    // ─── 注册 ───
    showRegisterDialog = false
    registerLoading = false
    registerDisplayName = ''

    // ─── 重命名 ───
    renamingCredId = ''
    renameValue = ''
    renameLoading = false

    // ─── 权限 ───
    get canView() { return this.portal.hasPerm('GET /api/account/passkey/credentials') }
    get canRegister() {
        return this.portal.hasPerm('POST /api/account/passkey/register/begin')
            && this.portal.hasPerm('POST /api/account/passkey/register/finish')
    }
    get canRename() { return this.portal.hasPerm('PUT /api/account/passkey/credential/:id') }
    get canDelete() { return this.portal.hasPerm('DELETE /api/account/passkey/credential/:id') }

    mounted() {
        if (this.canView) {
            this.loadPasskeyCredentials()
        }
    }

    async loadPasskeyCredentials() {
        if (this.passkeyLoading) {
            return
        }
        this.passkeyLoading = true
        this.loadFailed = false
        try {
            const { payload } = await api.accountPasskeyCredentialList()
            this.passkeyCredentials = payload || []
        } catch (error) {
            this.loadFailed = true
            throw error
        } finally {
            this.passkeyLoading = false
        }
    }

    openRegisterDialog() {
        if (!isWebAuthnSupported()) {
            this.portal.showNotification('error', this.$t('当前浏览器或环境不支持 Passkey（需要 HTTPS 且浏览器支持 WebAuthn）'))
            return
        }
        this.registerDisplayName = ''
        this.showRegisterDialog = true
    }

    closeRegisterDialog() {
        this.showRegisterDialog = false
        this.registerDisplayName = ''
    }

    async handleRegisterPasskey() {
        if (this.registerLoading) {
            return
        }
        this.registerLoading = true
        try {
            await registerPasskey(this.registerDisplayName || undefined)
            this.portal.showNotification('success', this.$t('Passkey 绑定成功！'))
            this.showRegisterDialog = false
            await this.loadPasskeyCredentials()
        } finally {
            this.registerLoading = false
        }
    }

    // ─── 重命名 ───
    startRename(cred: PasskeyCredential) {
        if (this.renameLoading) {
            return
        }
        this.renamingCredId = cred.idBase64
        this.renameValue = cred.displayName || ''
    }

    cancelRename() {
        if (this.renameLoading) {
            return
        }
        this.renamingCredId = ''
        this.renameValue = ''
    }

    async confirmRename(cred: PasskeyCredential) {
        if (this.renameLoading || this.renamingCredId !== cred.idBase64) {
            return
        }
        const name = this.renameValue.trim()
        if (!name || name === cred.displayName) {
            this.cancelRename()
            return
        }
        this.renameLoading = true
        try {
            await api.accountPasskeyCredentialNameUpdate(cred.idBase64, name)
            cred.displayName = name
            this.portal.showNotification('success', this.$t('凭证已重命名'))
        } finally {
            this.renameLoading = false
            this.cancelRename()
        }
    }

    // ─── 删除 ───
    handleDeletePasskey(credentialId: string) {
        this.portal.showConfirm({
            title: this.$t('删除 Passkey'),
            message: this.$t('确定要删除这个 Passkey 凭证吗？'),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.accountPasskeyCredentialDelete(credentialId)
                this.portal.showNotification('success', this.$t('Passkey 凭证已删除'))
                await this.loadPasskeyCredentials()
            }
        })
    }
}

export default toNative(AccountPasskeys)
</script>

<template>
  <div class="page">
    <div class="page-toolbar">
      <div class="flex items-center justify-between w-full gap-3">
        <div class="title-group-static">
          <div class="page-icon bg-purple-500">
            <i class="fas fa-fingerprint text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">Passkey</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('绑定或移除用于免密登录的 Passkey') }}</p>
          </div>
        </div>
        <button
          v-if="canRegister"
          type="button"
          class="btn btn-purple flex-shrink-0"
          :disabled="passkeyLoading"
          @click="openRegisterDialog"
        >
          <i class="fas fa-plus mr-2"></i>
          {{ $t('绑定新 Passkey') }}
        </button>
      </div>
    </div>

    <div v-if="canView" class="card-body">
      <div v-if="passkeyLoading">
        <div class="empty-state">
          <div class="spinner-lg"></div>
          <p class="text-slate-500">{{ $t('加载中...') }}</p>
        </div>
      </div>

      <div v-else-if="loadFailed && passkeyCredentials.length === 0" class="card-body">
        <div class="empty-state" role="status">
          <div class="empty-state-icon"><i class="fas fa-triangle-exclamation text-4xl text-amber-500" aria-hidden="true"></i></div>
          <p class="text-slate-600 font-medium mb-2">{{ $t('加载失败') }}</p>
          <button type="button" class="btn btn-secondary" @click="loadPasskeyCredentials">{{ $t('重试') }}</button>
        </div>
      </div>

      <div v-else-if="passkeyCredentials.length === 0" class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-fingerprint text-4xl text-slate-300"></i>
        </div>
        <p class="text-slate-600 font-medium mb-1">{{ $t('暂无 Passkey') }}</p>
        <p v-if="canRegister" class="text-sm text-slate-400">{{ $t('点击上方「绑定新 Passkey」开始设置') }}</p>
      </div>

      <div v-else class="space-y-4">
        <div
          v-for="cred in passkeyCredentials"
          :key="cred.idBase64"
          class="flex items-center justify-between p-4 bg-slate-50 rounded-xl border border-slate-200"
        >
          <div class="flex items-center gap-4 min-w-0">
            <div class="list-icon bg-purple-100 text-purple-600">
              <i class="fas fa-fingerprint"></i>
            </div>
            <div class="min-w-0">
              <!-- 重命名编辑态 -->
              <div v-if="renamingCredId === cred.idBase64" class="flex items-center gap-2">
                <input
                  v-model="renameValue"
                  class="input input-sm py-0.5 px-2 text-sm w-40"
                  :disabled="renameLoading"
                  autofocus
                  @keyup.enter="confirmRename(cred)"
                  @keyup.escape="cancelRename"
                />
                <button type="button" class="btn-icon btn-icon-emerald" :title="$t('保存')" :aria-label="$t('保存')" :aria-busy="renameLoading" :disabled="renameLoading" @click="confirmRename(cred)">
                  <i :class="renameLoading ? 'fas fa-spinner fa-spin text-xs' : 'fas fa-check text-xs'"></i>
                </button>
                <button type="button" class="btn-icon btn-icon-slate" :title="$t('取消')" :aria-label="$t('取消')" :disabled="renameLoading" @click="cancelRename">
                  <i class="fas fa-times text-xs"></i>
                </button>
              </div>
              <!-- 展示态 -->
              <div v-else class="flex items-center gap-1 group">
                <span class="text-sm font-medium text-slate-800 truncate">
                  {{ cred.displayName || 'Passkey #' + cred.idBase64.slice(0, 8) }}
                </span>
                <button
                  v-if="canRename"
                  class="btn-icon btn-icon-slate"
                  :title="$t('重命名')"
                  @click="startRename(cred)"
                >
                  <i class="fas fa-pen text-xs"></i>
                </button>
              </div>
              <div class="flex items-center gap-3 text-xs text-slate-500 mt-1">
                <span>{{ $t('添加于') }} {{ new Date(cred.addedAt).toLocaleDateString() }}</span>
              </div>
            </div>
          </div>
          <button
            v-if="canDelete"
            class="btn-icon btn-icon-red flex-shrink-0"
            :title="$t('删除')"
            @click="handleDeletePasskey(cred.idBase64)"
          >
            <i class="fas fa-trash-alt text-xs"></i>
          </button>
        </div>
      </div>
    </div>

    <!-- 注册弹窗 -->
    <BaseModal
      v-model="showRegisterDialog"
      :title="$t('绑定新 Passkey')"
      :loading="registerLoading"
      confirm-class="btn-purple"
      @confirm="handleRegisterPasskey"
      @cancel="closeRegisterDialog"
    >
      <div class="space-y-4">
        <div>
          <label class="form-label">{{ $t('凭证名称') }}</label>
          <input
            v-model="registerDisplayName"
            type="text"
            class="input"
            maxlength="50"
            @keyup.enter="handleRegisterPasskey"
          />
          <p class="form-help">{{ $t('可选') }} · {{ $t('如：MacBook Touch ID') }}</p>
        </div>
        <p class="text-sm text-slate-500">
          {{ $t('请确保您的设备支持 Passkey（如 Touch ID、Face ID 或安全密钥）。') }}
        </p>
      </div>
      <template #confirm-text>
        {{ $t('绑定') }}
      </template>
    </BaseModal>
  </div>
</template>
