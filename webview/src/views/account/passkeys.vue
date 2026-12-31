<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { PasskeyCredential } from '@/service/types'

import { registerPasskey, isWebAuthnSupported, PasskeyLocalError } from '@/helper/webauthn'

import BaseModal from '@/component/modal.vue'
import PageSearch from '@/component/page-search.vue'
import PageState from '@/component/page-state.vue'

@Component({
    components: { BaseModal, PageSearch, PageState }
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
    // 是否可查看 Passkey
    get canView() { return this.portal.hasPerm('GET /api/account/passkey/credentials') }
    // 是否可注册 Passkey
    get canRegister() {
        return this.portal.hasPerm('POST /api/account/passkey/register/begin')
            && this.portal.hasPerm('POST /api/account/passkey/register/finish')
    }
    // 是否可重命名 Passkey
    get canRename() { return this.portal.hasPerm('PUT /api/account/passkey/credential/:id') }
    // 是否可删除 Passkey
    get canDelete() { return this.portal.hasPerm('DELETE /api/account/passkey/credential/:id') }

    // 按搜索词过滤后的凭据
    get filteredCredentials() {
        const keyword = this.searchText.trim().toLowerCase()
        return this.passkeyCredentials.filter(cred =>
            this.credentialName(cred).toLowerCase().includes(keyword) || cred.idBase64.toLowerCase().includes(keyword)
        )
    }

    // 凭据的显示名称，未命名时使用 ID 前缀
    credentialName(cred: PasskeyCredential) {
        return cred.displayName || `Passkey #${cred.idBase64.slice(0, 8)}`
    }

    // 加载当前账号的 Passkey。
    async loadPasskeyCredentials() {
        if (this.passkeyLoading) {
            return
        }
        this.passkeyLoading = true
        this.loadFailed = false
        try {
            const { payload } = await api.accountPasskeyList()
            this.passkeyCredentials = payload || []
        } catch (error) {
            this.loadFailed = true
            throw error
        } finally {
            this.passkeyLoading = false
        }
    }

    // 打开注册弹窗，浏览器不支持时提示
    openRegisterDialog() {
        if (!isWebAuthnSupported()) {
            this.portal.showNotification('error', this.$t('当前浏览器或环境不支持 Passkey（需要 HTTPS 且浏览器支持 WebAuthn）'))
            return
        }
        this.registerDisplayName = ''
        this.showRegisterDialog = true
    }

    // 关闭注册弹窗
    closeRegisterDialog() {
        this.showRegisterDialog = false
        this.registerDisplayName = ''
    }

    // 注册新的 Passkey 并刷新列表。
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
    // 开始编辑凭据名称
    startRename(cred: PasskeyCredential) {
        if (this.renameLoading) {
            return
        }
        this.renamingCredId = cred.idBase64
        this.renameValue = cred.displayName || ''
    }

    // 取消编辑凭据名称
    cancelRename() {
        if (this.renameLoading) {
            return
        }
        this.renamingCredId = ''
        this.renameValue = ''
    }

    // 保存 Passkey 名称，名称为空或未变化时直接退出编辑。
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
            await api.accountPasskeyRename(cred.idBase64, name)
            cred.displayName = name
            this.portal.showNotification('success', this.$t('凭证已重命名'))
        } finally {
            this.renameLoading = false
        }
        this.cancelRename()
    }

    // ─── 删除 ───
    // 确认后删除 Passkey。
    handleDeletePasskey(credentialId: string) {
        this.portal.showConfirm({
            title: this.$t('删除 Passkey'),
            message: this.$t('确定要删除这个 Passkey 凭证吗？'),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.accountPasskeyDelete(credentialId)
                this.portal.showNotification('success', this.$t('Passkey 凭证已删除'))
                await this.loadPasskeyCredentials()
            }
        })
    }

    // ─── 生命周期 ───
    mounted() {
        if (this.canView) {
            this.loadPasskeyCredentials()
        }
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
            <p class="title-subtitle-truncate">{{ $t('绑定或移除用于免密登录的 Passkey') }}</p>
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
            <p class="title-subtitle-truncate">{{ $t('绑定或移除用于免密登录的 Passkey') }}</p>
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
      <PageState v-if="passkeyLoading" loading />
      <PageState v-else-if="loadFailed && passkeyCredentials.length === 0" failed :retry="loadPasskeyCredentials" />
      <PageState
        v-else-if="filteredCredentials.length === 0" icon="fa-fingerprint"
        :title="passkeyCredentials.length ? $t('未找到匹配凭据') : $t('暂无 Passkey')"
        :description="passkeyCredentials.length ? $t('尝试更换关键词或清空搜索条件') : canRegister ? $t('点击上方「绑定新 Passkey」开始设置') : ''"
      />
      <template v-else>
        <div class="card-table card-table-desktop">
          <table class="data-table">
            <thead>
              <tr class="data-table-heading">
                <th class="th">{{ $t('凭证名称') }}</th>
                <th class="th">{{ $t('创建时间') }}</th>
                <th v-if="canRename || canDelete" class="w-28 th-right">{{ $t('操作') }}</th>
              </tr>
            </thead>
            <tbody class="data-table-body">
              <tr v-for="cred in filteredCredentials" :key="cred.idBase64" class="data-table-row">
                <td class="td-resource">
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
                      <i class="fas fa-pen-to-square text-xs" aria-hidden="true"></i>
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
        <div class="card-list-mobile">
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
                <i class="fas fa-pen-to-square text-xs" aria-hidden="true"></i><span class="text-xs ml-1">{{ $t('重命名') }}</span>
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
      </div>
      <template #footer-note>
        {{ $t('请确保您的设备支持 Passkey（如 Touch ID、Face ID 或安全密钥）') }}
      </template>
      <template #confirm-text>
        {{ $t('绑定') }}
      </template>
    </BaseModal>
  </div>
</template>
