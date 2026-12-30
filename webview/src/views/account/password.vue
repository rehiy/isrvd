<script lang="ts">
import QRCode from 'qrcode'
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { copyToClipboard } from '@/helper/dom'

@Component
class AccountPassword extends Vue {
    portal = usePortal()

    passwordForm = { oldPassword: '', newPassword: '', confirmPassword: '' }
    passwordLoading = false

    twoFactorLoading = false
    twoFactorEnabled: boolean | null = null
    totpSetup = { secret: '', qrcode: '', code: '' }
    totpDisableCode = ''

    get canSavePassword() {
        const { newPassword, confirmPassword } = this.passwordForm
        return !this.passwordLoading && !!newPassword && newPassword === confirmPassword
    }

    // ─── 权限 ───
    get canViewTOTP() { return this.portal.hasPerm('GET /api/account/2fa/status') }
    get canEnableTOTP() {
        return this.portal.hasPerm('POST /api/account/2fa/totp/begin')
            && this.portal.hasPerm('POST /api/account/2fa/totp/enable')
    }
    get canDisableTOTP() { return this.portal.hasPerm('POST /api/account/2fa/totp/disable') }

    async mounted() {
        await this.loadTOTP()
    }

    async loadTOTP(refreshStatus = false) {
        if (this.twoFactorLoading || !this.canViewTOTP) {
            return
        }
        this.twoFactorLoading = true
        try {
            if (refreshStatus || this.twoFactorEnabled === null) {
                const { payload } = await api.accountTwoFactorStatus()
                this.twoFactorEnabled = payload?.enabled ?? null
            }
            if (this.twoFactorEnabled !== false || !this.canEnableTOTP) {
                return
            }
            const { payload } = await api.accountTOTPBegin()
            if (!payload?.secret) {
                return
            }
            this.totpSetup = { secret: payload.secret, qrcode: '', code: '' }
            if (payload.uri) {
                try {
                    this.totpSetup.qrcode = await QRCode.toDataURL(payload.uri, { width: 200, margin: 1 })
                } catch {
                    // 二维码生成失败时仍可手动输入密钥。
                }
            }
        } finally {
            this.twoFactorLoading = false
        }
    }

    async handleTOTPEnable() {
        if (this.twoFactorLoading) {
            return
        }
        if (!this.totpSetup.code) {
            this.portal.showNotification('error', this.$t('请输入认证器中的验证码'))
            return
        }
        this.twoFactorLoading = true
        try {
            await api.accountTOTPEnable({ secret: this.totpSetup.secret, code: this.totpSetup.code })
            this.portal.showNotification('success', this.$t('TOTP 二次验证已启用'))
            this.totpSetup = { secret: '', qrcode: '', code: '' }
            this.twoFactorEnabled = true
        } finally {
            this.twoFactorLoading = false
        }
    }

    async handleTOTPDisable() {
        if (this.twoFactorLoading) {
            return
        }
        if (!this.totpDisableCode) {
            this.portal.showNotification('error', this.$t('请输入当前验证码'))
            return
        }
        this.twoFactorLoading = true
        try {
            await api.accountTOTPDisable({ code: this.totpDisableCode })
            this.portal.showNotification('success', this.$t('TOTP 二次验证已禁用'))
            this.totpDisableCode = ''
            this.twoFactorEnabled = false
        } finally {
            this.twoFactorLoading = false
        }
        await this.loadTOTP()
    }

    async copyTOTPSecret() {
        const ok = await copyToClipboard(this.totpSetup.secret)
        this.portal.showNotification(ok ? 'success' : 'error', ok ? this.$t('密钥已复制到剪贴板') : this.$t('复制失败，请手动复制'))
    }

    async handleChangePassword() {
        if (this.passwordLoading) {
            return
        }
        if (!this.passwordForm.newPassword) {
            this.portal.showNotification('error', this.$t('请输入新密码'))
            return
        }
        if (this.passwordForm.newPassword !== this.passwordForm.confirmPassword) {
            this.portal.showNotification('error', this.$t('两次输入的密码不一致'))
            return
        }
        const minLen = this.portal.passwordMinLength
        if (this.passwordForm.newPassword.length < minLen) {
            this.portal.showNotification('error', this.$t('密码长度至少 {0} 位', minLen))
            return
        }
        this.passwordLoading = true
        try {
            await api.accountPasswordChange({
                oldPassword: this.passwordForm.oldPassword,
                newPassword: this.passwordForm.newPassword
            })
            this.portal.showNotification('success', this.$t('密码修改成功'))
            this.passwordForm = { oldPassword: '', newPassword: '', confirmPassword: '' }
        } finally {
            this.passwordLoading = false
        }
    }
}

export default toNative(AccountPassword)
</script>

<template>
  <div class="page">
    <div class="page-toolbar flex items-center justify-between gap-3">
      <div class="title-group">
        <div class="page-icon bg-indigo-500">
          <i class="fas fa-lock text-white" aria-hidden="true"></i>
        </div>
        <div class="min-w-0">
          <h1 class="title-text">{{ $t('账号安全') }}</h1>
          <p class="title-subtitle hidden md:flex">{{ $t('更新登录密码，并管理密码登录的二次验证') }}</p>
          <p class="title-subtitle-truncate block md:hidden">{{ $t('密码与二次验证') }}</p>
        </div>
      </div>
      <button
        type="submit"
        form="account-password-form"
        :disabled="!canSavePassword"
        :aria-busy="passwordLoading"
        class="btn btn-indigo shrink-0 whitespace-nowrap max-md:w-9 max-md:px-0"
        :title="$t('保存')"
      >
        <i :class="passwordLoading ? 'fas fa-spinner fa-spin' : 'fas fa-floppy-disk'" aria-hidden="true"></i>
        <span class="max-md:sr-only">{{ $t('保存') }}</span>
      </button>
    </div>

    <div class="card-body">
      <div class="max-w-4xl space-y-6">
        <form id="account-password-form" class="space-y-4" @submit.prevent="handleChangePassword">
          <div class="config-section-heading">
            <h2 class="config-section-title">{{ $t('密码') }}</h2>
            <p class="config-section-description">{{ $t('输入原密码并设置新的登录密码') }}</p>
          </div>
          <label class="block">
            <span class="form-label">{{ $t('原密码') }}</span>
            <input v-model="passwordForm.oldPassword" type="password" class="input" :placeholder="$t('请输入原密码')" autocomplete="current-password" />
          </label>
          <label class="block">
            <span class="form-label">{{ $t('新密码') }}</span>
            <input v-model="passwordForm.newPassword" type="password" class="input" :placeholder="$t('请输入新密码（至少 {0} 位）', portal.passwordMinLength)" autocomplete="new-password" />
          </label>
          <label class="block">
            <span class="form-label">{{ $t('确认密码') }}</span>
            <input v-model="passwordForm.confirmPassword" type="password" class="input" :placeholder="$t('请再次输入新密码')" autocomplete="new-password" />
          </label>
          <p class="form-help">{{ $t('修改密码后，已签发的 API 令牌 将自动失效，请按需重新创建') }}</p>
        </form>

        <section v-if="canViewTOTP" class="space-y-4">
          <div class="config-section-heading flex flex-wrap items-center justify-between gap-2">
            <div class="min-w-0">
              <h2 class="config-section-title">{{ $t('二次验证（TOTP）') }}</h2>
              <p class="config-section-description">{{ $t('仅账号密码登录触发，不影响 Passkey、OIDC 和 API 令牌') }}</p>
            </div>
            <span v-if="twoFactorEnabled !== null" class="badge-sm" :class="twoFactorEnabled ? 'badge-success' : 'badge-muted'">
              {{ twoFactorEnabled ? $t('已启用') : $t('未启用') }}
            </span>
          </div>

          <div v-if="twoFactorEnabled === null || (twoFactorEnabled === false && canEnableTOTP && !totpSetup.secret)" class="flex flex-wrap items-center gap-2">
            <p class="form-help" role="status">{{ twoFactorLoading ? $t('加载中...') : $t('加载失败') }}</p>
            <button v-if="!twoFactorLoading" type="button" class="btn btn-secondary btn-sm" @click="loadTOTP(true)">{{ $t('重试') }}</button>
          </div>
          <div v-else-if="twoFactorEnabled === false && canEnableTOTP" class="flex flex-col sm:flex-row gap-4 items-start">
            <img v-if="totpSetup.qrcode" :src="totpSetup.qrcode" alt="TOTP QR Code" class="w-40 h-40 rounded-lg border border-slate-200 shrink-0" />
            <div class="w-full min-w-0 space-y-4 sm:flex-1">
              <div>
                <label for="account-totp-secret" class="form-label">{{ $t('无法扫码？手动输入密钥') }}</label>
                <div class="flex gap-2">
                  <input id="account-totp-secret" class="input font-mono flex-1 min-w-0" readonly :value="totpSetup.secret" />
                  <button type="button" class="btn btn-secondary shrink-0" @click="copyTOTPSecret">
                    <i class="fas fa-copy" aria-hidden="true"></i>
                    {{ $t('复制') }}
                  </button>
                </div>
              </div>
              <div>
                <label for="account-totp-enable-code" class="form-label">{{ $t('验证码') }}</label>
                <div class="flex gap-2">
                  <input
                    id="account-totp-enable-code"
                    v-model="totpSetup.code"
                    type="text"
                    inputmode="numeric"
                    autocomplete="one-time-code"
                    class="input font-mono flex-1 min-w-0"
                    :placeholder="$t('请输入 App 中的 6 位验证码')"
                  />
                  <button type="button" class="btn btn-emerald shrink-0" :disabled="twoFactorLoading || !totpSetup.code" :aria-busy="twoFactorLoading" @click="handleTOTPEnable">
                    <i :class="twoFactorLoading ? 'fas fa-spinner fa-spin' : 'fas fa-check'" aria-hidden="true"></i>
                    {{ $t('绑定') }}
                  </button>
                </div>
              </div>
            </div>
          </div>

          <div v-else-if="twoFactorEnabled && canDisableTOTP">
            <label for="account-totp-disable-code" class="form-label">{{ $t('输入当前验证码以禁用') }}</label>
            <div class="flex gap-2">
              <input
                id="account-totp-disable-code"
                v-model="totpDisableCode"
                type="text"
                inputmode="numeric"
                autocomplete="one-time-code"
                class="input font-mono flex-1 min-w-0"
                :placeholder="$t('请输入认证器中的 6 位验证码')"
              />
              <button type="button" class="btn btn-amber shrink-0" :disabled="twoFactorLoading || !totpDisableCode" :aria-busy="twoFactorLoading" @click="handleTOTPDisable">
                <i :class="twoFactorLoading ? 'fas fa-spinner fa-spin' : 'fas fa-ban'" aria-hidden="true"></i>
                {{ $t('禁用') }}
              </button>
            </div>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>
