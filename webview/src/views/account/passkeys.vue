<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { PasskeyCredential } from '@/service/types'

import { registerPasskey, isWebAuthnSupported, PasskeyLocalError } from '@/helper/webauthn'

import BaseModal from '@/component/modal.vue'
import PageSearch from '@/component/page-search.vue'

@Component({
    components: { BaseModal, PageSearch }
})
class AccountPasskeys extends Vue {
    portal = usePortal()
    @Setup(useId) readonly formId!: string

    passkeyLoading = false
    loadFailed = false
    searchText = ''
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

    get filteredCredentials() {
        const keyword = this.searchText.trim().toLowerCase()
        return this.passkeyCredentials.filter(cred =>
            this.credentialName(cred).toLowerCase().includes(keyword) || cred.idBase64.toLowerCase().includes(keyword)
        )
    }

    credentialName(cred: PasskeyCredential) {
        return cred.displayName || `Passkey #${cred.idBase64.slice(0, 8)}`
    }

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
        } catch (error) {
            if (!(error instanceof PasskeyLocalError)) {
                throw error
            }
            this.portal.showNotification('error', error.message)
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

    async confirmRename() {
        const cred = this.passkeyCredentials.find(item => item.idBase64 === this.renamingCredId)
        if (this.renameLoading || !cred) {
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
      <div class="toolbar-desktop flex-wrap gap-3">
        <div class="title-group">
          <div class="page-icon bg-purple-500">
            <i class="fas fa-fingerprint text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">Passkey</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('绑定或移除用于免密登录的 Passkey') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-if="canView" v-model="searchText" search-key="account-passkeys" :placeholder="$t('请输入搜索关键词...')" focus-color="purple" type-to-search />
          <button v-if="canRegister" type="button" class="btn btn-purple" :disabled="passkeyLoading" @click="openRegisterDialog">
            <i class="fas fa-plus"></i>{{ $t('绑定新 Passkey') }}
          </button>
        </div>
      </div>
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-purple-500">
            <i class="fas fa-fingerprint text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">Passkey</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('绑定或移除用于免密登录的 Passkey') }}</p>
          </div>
        </div>
        <button v-if="canRegister" type="button" class="btn btn-purple btn-square shrink-0" :title="$t('绑定新 Passkey')" :aria-label="$t('绑定新 Passkey')" :disabled="passkeyLoading" @click="openRegisterDialog">
          <i class="fas fa-plus"></i>
        </button>
      </div>
    </div>

    <div v-if="canView" class="mobile-search">
      <PageSearch v-model="searchText" search-key="account-passkeys" :placeholder="$t('请输入搜索关键词...')" width-class="w-full" focus-color="purple" />
    </div>

    <template v-if="canView">
      <div v-if="passkeyLoading" class="card-body">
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
      <div v-else-if="filteredCredentials.length === 0" class="card-body">
        <div class="empty-state">
          <div class="empty-state-icon">
            <i class="fas fa-fingerprint text-4xl text-slate-300"></i>
          </div>
          <p class="text-slate-600 font-medium mb-1">{{ passkeyCredentials.length ? $t('未找到匹配凭据') : $t('暂无 Passkey') }}</p>
          <p v-if="passkeyCredentials.length" class="text-sm text-slate-400">{{ $t('尝试更换关键词或清空搜索条件') }}</p>
          <p v-else-if="canRegister" class="text-sm text-slate-400">{{ $t('点击上方「绑定新 Passkey」开始设置') }}</p>
        </div>
      </div>
      <template v-else>
        <div class="card-table hidden md:block">
          <table class="w-full border-collapse">
            <thead>
              <tr class="bg-slate-100 border-b border-slate-200">
                <th class="th">{{ $t('凭证名称') }}</th>
                <th class="th">{{ $t('创建时间') }}</th>
                <th v-if="canRename || canDelete" class="w-28 th-right">{{ $t('操作') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100">
              <tr v-for="cred in filteredCredentials" :key="cred.idBase64" class="hover:bg-slate-50 transition-colors">
                <td class="px-4 py-3 max-w-[280px]">
                  <div class="inline-info">
                    <div class="row-icon bg-purple-400">
                      <i class="fas fa-fingerprint text-white text-sm"></i>
                    </div>
                    <span class="item-title" :title="credentialName(cred)">{{ credentialName(cred) }}</span>
                  </div>
                </td>
                <td class="td-text">{{ new Date(cred.addedAt).toLocaleDateString() }}</td>
                <td v-if="canRename || canDelete" class="px-4 py-3">
                  <div class="table-actions">
                    <button v-if="canRename" type="button" class="btn-icon btn-icon-blue" :title="$t('重命名')" :aria-label="$t('重命名')" @click="startRename(cred)">
                      <i class="fas fa-pen text-xs"></i>
                    </button>
                    <button v-if="canDelete" type="button" class="btn-icon btn-icon-red" :title="$t('删除')" :aria-label="$t('删除')" @click="handleDeletePasskey(cred.idBase64)">
                      <i class="fas fa-trash text-xs"></i>
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="card-body md:hidden space-y-3">
          <div v-for="cred in filteredCredentials" :key="cred.idBase64" class="card-interactive">
            <div class="card-info-row">
              <div class="list-icon bg-purple-400">
                <i class="fas fa-fingerprint text-white"></i>
              </div>
              <div class="min-w-0">
                <span class="item-title-sm" :title="credentialName(cred)">{{ credentialName(cred) }}</span>
                <span class="item-subtitle">{{ $t('添加于') }} {{ new Date(cred.addedAt).toLocaleDateString() }}</span>
              </div>
            </div>
            <div v-if="canRename || canDelete" class="card-actions">
              <button v-if="canRename" type="button" class="btn-icon btn-icon-blue" @click="startRename(cred)">
                <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('重命名') }}</span>
              </button>
              <button v-if="canDelete" type="button" class="btn-icon btn-icon-red" @click="handleDeletePasskey(cred.idBase64)">
                <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
              </button>
            </div>
          </div>
        </div>
      </template>
    </template>

    <BaseModal
      :model-value="!!renamingCredId"
      :title="$t('重命名')"
      :loading="renameLoading"
      :confirm-form="formId"
      confirm-class="btn-purple"
      @cancel="cancelRename"
    >
      <form :id="formId" @submit.prevent="confirmRename">
        <label class="block">
          <span class="form-label">{{ $t('凭证名称') }}</span>
          <input v-model="renameValue" type="text" class="input" autofocus />
        </label>
      </form>
      <template #confirm-text>{{ $t('保存') }}</template>
    </BaseModal>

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
          <label class="block">
            <span class="form-label">{{ $t('凭证名称') }}</span>
            <input
              v-model="registerDisplayName"
              type="text"
              class="input"
              maxlength="50"
              @keyup.enter="handleRegisterPasskey"
            />
          </label>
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
