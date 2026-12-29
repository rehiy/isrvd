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
    twoFactorEnabled = false
    totpSetup = { secret: '', qrcode: '', code: '' }
    totpDisableCode = ''

    // ─── 权限 ───
    get canViewTOTP() { return this.portal.hasPerm('GET /api/account/2fa/status') }
    get canEnableTOTP() {
        return this.portal.hasPerm('POST /api/account/2fa/totp/begin')
            && this.portal.hasPerm('POST /api/account/2fa/totp/enable')
    }
    get canDisableTOTP() { return this.portal.hasPerm('POST /api/account/2fa/totp/disable') }

    async mounted() {
        if (!this.canViewTOTP) {
            return
        }
        await this.loadTwoFactorStatus()
        if (!this.twoFactorEnabled && this.canEnableTOTP) {
            await this.handleTOTPBegin()
        }
    }

    async loadTwoFactorStatus() {
        this.twoFactorLoading = true
        try {
            const { payload } = await api.accountTwoFactorStatus()
            this.twoFactorEnabled = !!payload?.enabled
        } finally {
            this.twoFactorLoading = false
        }
    }

    async handleTOTPBegin() {
        this.twoFactorLoading = true
        try {
            const { payload } = await api.accountTOTPBegin()
            const uri = payload?.uri || ''
            const qrcode = uri ? await QRCode.toDataURL(uri, { width: 200, margin: 1 }) : ''
            this.totpSetup = { secret: payload?.secret || '', qrcode, code: '' }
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
            await this.loadTwoFactorStatus()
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
            await this.loadTwoFactorStatus()
            if (!this.twoFactorEnabled) {
                await this.handleTOTPBegin()
            }
        } finally {
            this.twoFactorLoading = false
        }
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
    <div class="page-toolbar">
      <div class="toolbar-desktop">
        <div class="title-group">
          <div class="page-icon bg-blue-500">
            <i class="fas fa-lock text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('账号安全') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('更新登录密码，并管理密码登录的二次验证') }}</p>
          </div>
        </div>
        <div class="action-group">
          <button
            type="button"
            :disabled="passwordLoading || !passwordForm.newPassword || passwordForm.newPassword !== passwordForm.confirmPassword"
            :aria-busy="passwordLoading"
            class="btn btn-blue"
            @click="handleChangePassword"
          >
            <i v-if="!passwordLoading" class="fas fa-check"></i>
            <i v-else class="fas fa-spinner fa-spin"></i>
            {{ $t('保存') }}
          </button>
        </div>
      </div>

      <div class="toolbar-mobile gap-3">
        <div class="title-group flex-1">
          <div class="page-icon bg-blue-500 flex-shrink-0">
            <i class="fas fa-lock text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('账号安全') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('密码与二次验证') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button
            type="button"
            :disabled="passwordLoading || !passwordForm.newPassword || passwordForm.newPassword !== passwordForm.confirmPassword"
            :aria-busy="passwordLoading"
            class="btn btn-blue btn-square"
            :title="$t('保存')"
            @click="handleChangePassword"
          >
            <i v-if="!passwordLoading" class="fas fa-check text-sm"></i>
            <i v-else class="fas fa-spinner fa-spin text-sm"></i>
          </button>
        </div>
      </div>
    </div>

    <div class="card-body space-y-6">
      <!-- 修改密码 -->
      <section class="max-w-4xl space-y-4">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('原密码') }}</span>
            <input v-model="passwordForm.oldPassword" type="password" class="input" :placeholder="$t('请输入原密码')" autocomplete="current-password" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('新密码') }}</span>
            <input v-model="passwordForm.newPassword" type="password" class="input" :placeholder="$t('请输入新密码（至少 {0} 位）', portal.passwordMinLength)" autocomplete="new-password" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('确认密码') }}</span>
            <input v-model="passwordForm.confirmPassword" type="password" class="input" :placeholder="$t('请再次输入新密码')" autocomplete="new-password" />
          </label>
        </div>
        <p class="text-xs text-slate-400">{{ $t('修改密码后，已签发的 API Key 将自动失效，请按需重新创建') }}</p>
      </section>

      <hr v-if="canViewTOTP" class="form-divider max-w-4xl" />

      <!-- 二次验证 -->
      <section v-if="canViewTOTP" class="max-w-4xl space-y-4">
        <div class="flex items-center justify-between gap-3">
          <div class="inline-info">
            <span class="card-icon bg-indigo-100 text-indigo-600"><i class="fas fa-shield-halved"></i></span>
            <div class="min-w-0">
              <h2 class="config-section-title truncate">{{ $t('二次验证（TOTP）') }}</h2>
              <p class="text-xs text-slate-400 mt-0.5 truncate">{{ $t('仅账号密码登录触发，不影响 Passkey、OIDC 和 API Token') }}</p>
            </div>
          </div>
          <span class="badge flex-shrink-0" :class="twoFactorEnabled ? 'badge-success' : 'badge-muted'">
            {{ twoFactorEnabled ? $t('已启用') : $t('未启用') }}
          </span>
        </div>

        <!-- 未启用：绑定入口 -->
        <div v-if="!twoFactorEnabled && canEnableTOTP" class="flex flex-col sm:flex-row gap-4 items-start">
          <img v-if="totpSetup.qrcode" :src="totpSetup.qrcode" alt="TOTP QR Code" class="w-40 h-40 rounded-lg border border-slate-200 flex-shrink-0" />
          <div v-else class="w-40 h-40 rounded-lg border border-slate-200 flex-shrink-0 flex items-center justify-center bg-slate-50">
            <i class="fas fa-spinner fa-spin text-slate-400 text-2xl"></i>
          </div>
          <div class="flex-1 min-w-0 space-y-3">
            <div>
              <label class="form-label">{{ $t('无法扫码？手动输入密钥') }}</label>
              <div class="flex gap-2">
                <input class="input font-mono flex-1 min-w-0" readonly :value="totpSetup.secret" />
                <button type="button" class="btn btn-secondary flex-shrink-0" @click="copyTOTPSecret">
                  <i class="fas fa-copy"></i>
                  {{ $t('复制') }}
                </button>
              </div>
            </div>
            <div>
              <label class="form-label">{{ $t('验证码') }}</label>
              <div class="flex gap-2">
                <input v-model="totpSetup.code" type="text" inputmode="numeric" autocomplete="one-time-code" class="input flex-1 font-mono" :placeholder="$t('请输入 App 中的 6 位验证码')" />
                <button type="button" class="btn btn-indigo flex-shrink-0" :disabled="twoFactorLoading || !totpSetup.code" :aria-busy="twoFactorLoading" @click="handleTOTPEnable">
                  <i v-if="twoFactorLoading" class="fas fa-spinner fa-spin"></i>
                  <i v-else class="fas fa-check"></i> {{ $t('绑定') }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- 已启用：禁用入口 -->
        <div v-else-if="twoFactorEnabled && canDisableTOTP" class="space-y-2">
          <label class="form-label">{{ $t('输入当前验证码以禁用') }}</label>
          <div class="flex gap-2">
            <input
              v-model="totpDisableCode"
              type="text"
              inputmode="numeric"
              autocomplete="one-time-code"
              class="input flex-1 font-mono"
              :placeholder="$t('请输入认证器中的 6 位验证码')"
            />
            <button type="button" class="btn btn-danger flex-shrink-0" :disabled="twoFactorLoading || !totpDisableCode" :aria-busy="twoFactorLoading" @click="handleTOTPDisable">
              <i v-if="twoFactorLoading" class="fas fa-spinner fa-spin"></i>
              <i v-else class="fas fa-ban"></i>
              {{ $t('禁用') }}
            </button>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
