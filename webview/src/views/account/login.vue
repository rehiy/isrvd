<script lang="ts">
import { defineAsyncComponent } from 'vue'
import { Component, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { absUrl } from '@/service/client'

import { saveOIDCReturnTarget } from '@/helper/oidc'
import { loginWithPasskey, PasskeyLocalError } from '@/helper/webauthn'

import LocaleSwitch from '@/component/locale-switch.vue'
import ThemeSwitch from '@/component/theme-switch.vue'

import logoSvg from '@/assets/logo.svg?raw'

@Component({
    components: { LocaleSwitch, ThemeSwitch, LoginRunner: defineAsyncComponent(() => import('./login-runner.vue')) }
})
class Login extends Vue {
    portal = usePortal()
    @Ref readonly totpInput?: HTMLInputElement

    // ─── 数据属性 ───
    logoSvg = logoSvg
    loading = false
    passkeyLoading = false
    oidcLoading = false
    passwordVisible = false
    loginForm = {
        username: '',
        password: ''
    }
    totpForm = {
        code: ''
    }
    twoFactorRequired = false

    // ─── 计算属性 ───
    // 是否有登录正在进行
    get loginBusy() {
        return this.loading || this.passkeyLoading || this.oidcLoading
    }

    // 是否可使用密码登录
    get passwordLogin() {
        return this.portal.passwordDisabled === false && !this.portal.headerMode
    }

    // 是否可使用 OIDC 或 Passkey 登录
    get thirdPartyLogin() {
        return !this.portal.headerMode && (this.portal.oidcEnabled || this.portal.passkeyEnabled)
    }

    // 没有任何可交互登录方式时的说明（模板中再翻译）
    get loginNotice() {
        if (this.portal.headerMode) {
            return '当前使用 Header 认证，请通过上游认证网关访问'
        }
        if (!this.passwordLogin && !this.thirdPartyLogin) {
            return this.portal.passwordDisabled === null
                ? '加载失败，请刷新重试'
                : '密码登录已禁用，请联系管理员配置其他登录方式'
        }
        return ''
    }

    // ─── 方法 ───
    // 验证码输满六位后自动登录
    @Watch('totpForm.code')
    async onTOTPCodeChange(code: string) {
        if (this.twoFactorRequired && this.passwordLogin && this.loginForm.username && this.loginForm.password && /^\d{6}$/.test(code)) {
            await this.handleLogin()
        }
    }

    // 账号密码登录；需要二次验证时转入验证码输入，使用默认密码时引导修改。
    async handleLogin() {
        if (this.loginBusy) {
            return
        }
        this.passwordVisible = false
        this.loading = true
        try {
            const { payload } = await api.accountLogin({
                ...this.loginForm,
                totpCode: this.twoFactorRequired ? this.totpForm.code : undefined
            })
            if (!payload) {
                return
            }
            if (payload.twoFactorRequired) {
                this.twoFactorRequired = true
                this.totpForm.code = ''
                await this.$nextTick()
                this.totpInput?.focus()
                return
            }
            if (!payload.token) {
                return
            }

            // 使用默认密码登录，在清空表单之前检测
            const isDefaultPassword = this.loginForm.password === 'admin'

            this.portal.setAuth({ authMode: 'jwt', token: payload.token, username: payload.username })
            await this.portal.refresh()
            this.loginForm.username = ''
            this.loginForm.password = ''
            this.totpForm.code = ''
            this.twoFactorRequired = false
            if (isDefaultPassword) {
                this.$router.push('/account/password')
            }
        } finally {
            this.loading = false
        }
    }

    // 清除两步验证状态
    resetTwoFactor() {
        this.twoFactorRequired = false
        this.totpForm.code = ''
    }

    // 从登录页返回时恢复 OIDC 按钮
    resetOIDCLoading() {
        this.oidcLoading = false
    }

    // 记录返回地址并跳转到 OIDC 登录。
    handleOIDCLogin() {
        if (this.loginBusy) {
            return
        }
        this.oidcLoading = true
        try {
            saveOIDCReturnTarget()
            const url = new URL(absUrl('account/oidc/login'))
            url.searchParams.set('lang', this.portal.locale)
            window.location.assign(url.toString())
        } catch (error) {
            this.resetOIDCLoading()
            throw error
        }
    }

    // ─── Passkey 登录 ───
    // 使用 Passkey 登录，用户名可留空。
    async handlePasskeyLogin() {
        if (this.loginBusy) {
            return
        }
        this.passkeyLoading = true
        try {
            const result = await loginWithPasskey(this.loginForm.username || undefined)
            this.portal.setAuth({ authMode: 'jwt', ...result })
            await this.portal.refresh()
        } catch (error) {
            if (!(error instanceof PasskeyLocalError)) {
                throw error
            }
            this.portal.showNotification('error', error.message)
        } finally {
            this.passkeyLoading = false
        }
    }

    // ─── 生命周期 ───
    mounted() {
        window.addEventListener('pageshow', this.resetOIDCLoading)
    }

    unmounted() {
        window.removeEventListener('pageshow', this.resetOIDCLoading)
    }
}

export default toNative(Login)
</script>

<template>
  <div class="login-stage">
    <!-- 低调柔雾融合背景与细微网格 -->
    <div class="login-fusion-field" aria-hidden="true">
      <div class="login-fusion-blobs">
        <div class="login-orb login-orb-primary"></div>
        <div class="login-orb login-orb-secondary"></div>
        <div class="login-orb login-orb-tertiary"></div>
      </div>
      <div class="login-focus-aura"></div>
      <div class="login-grid"></div>
    </div>

    <!-- 右上角主题与多语言切换 -->
    <div class="login-toolbar translucent-surface login-slot login-slot-1">
      <ThemeSwitch />
      <div class="login-toolbar-divider" aria-hidden="true"></div>
      <LocaleSwitch />
    </div>

    <!-- 登录表单：无卡片，直接融入全屏背景 -->
    <main class="login-shell">
      <!-- 头部：全彩 Logo，进场由线条依次勾勒 -->
      <div class="login-slot login-slot-1 text-center mb-2">
        <div class="login-logo" role="img" aria-label="iSrvd" v-html="logoSvg"></div>
        <h1 class="text-2xl font-bold tracking-tight text-slate-800 mb-1.5">{{ $t('欢迎回来') }}</h1>
        <p class="text-sm text-slate-500">{{ $t('登录到 iSrvd 管理面板') }}</p>
      </div>

      <form v-if="passwordLogin" class="space-y-4" @submit.prevent="handleLogin">
        <div class="login-slot login-slot-2">
          <label for="username" class="form-label">
            {{ $t('用户名') }}
          </label>
          <div class="login-input-frame">
            <div class="login-input-icon">
              <i class="fas fa-user" aria-hidden="true"></i>
            </div>
            <input
              id="username"
              v-model="loginForm.username"
              name="username"
              type="text"
              autocomplete="username"
              autocapitalize="off"
              autocorrect="off"
              :spellcheck="false"
              enterkeyhint="next"
              required
              class="input pl-11"
              :placeholder="$t('请输入用户名')"
              @input="resetTwoFactor"
            >
          </div>
        </div>

        <div class="login-slot login-slot-3">
          <label for="password" class="form-label">
            {{ $t('密码') }}
          </label>
          <div class="login-input-frame">
            <div class="login-input-icon">
              <i class="fas fa-lock" aria-hidden="true"></i>
            </div>
            <input
              id="password"
              v-model="loginForm.password"
              name="password"
              :type="passwordVisible ? 'text' : 'password'"
              autocomplete="current-password"
              autocapitalize="off"
              autocorrect="off"
              :spellcheck="false"
              :enterkeyhint="twoFactorRequired ? 'next' : 'done'"
              required
              class="input pl-11 pr-12 [&::-ms-reveal]:hidden"
              :placeholder="$t('请输入密码')"
              @input="resetTwoFactor"
            >
            <button
              type="button"
              class="btn-icon btn-icon-slate absolute inset-y-1 right-1 w-9 rounded-lg"
              :aria-label="$t('显示密码')"
              :aria-pressed="passwordVisible"
              @click="passwordVisible = !passwordVisible"
            >
              <i class="fas" :class="passwordVisible ? 'fa-eye-slash' : 'fa-eye'" aria-hidden="true"></i>
            </button>
          </div>
        </div>

        <div v-if="twoFactorRequired" class="login-slot login-slot-totp">
          <label for="totp-code" class="form-label">
            {{ $t('二次验证码') }}
          </label>
          <div class="login-input-frame">
            <div class="login-input-icon">
              <i class="fas fa-shield-halved" aria-hidden="true"></i>
            </div>
            <input
              id="totp-code"
              ref="totpInput"
              v-model="totpForm.code"
              name="totp-code"
              type="text"
              inputmode="numeric"
              autocomplete="one-time-code"
              aria-describedby="totp-help"
              enterkeyhint="done"
              required
              class="input pl-11"
              :placeholder="$t('请输入 6 位验证码')"
            >
          </div>
          <p id="totp-help" class="form-help">{{ $t('该账户已启用 TOTP 二次验证，请输入认证器 App 中的动态验证码') }}</p>
        </div>

        <div class="login-slot login-slot-4 pt-2">
          <button
            type="submit"
            :disabled="loginBusy || (twoFactorRequired && !totpForm.code)"
            :aria-busy="loading"
            class="btn btn-primary login-submit-btn w-full"
          >
            <i v-if="loading" class="fas fa-spinner fa-spin mr-1.5" aria-hidden="true"></i>
            <i v-else class="fas fa-sign-in-alt mr-1.5" aria-hidden="true"></i>
            {{ twoFactorRequired ? $t('验证并登录') : $t('登录') }}
          </button>
        </div>
      </form>

      <template v-if="thirdPartyLogin">
        <hr v-if="passwordLogin" class="form-divider login-slot login-slot-5" />
        <div class="login-slot login-slot-5 space-y-3">
          <button
            v-if="portal.passkeyEnabled"
            type="button"
            class="btn btn-emerald login-alt-btn w-full"
            :disabled="loginBusy"
            :aria-busy="passkeyLoading"
            @click="handlePasskeyLogin"
          >
            <i v-if="passkeyLoading" class="fas fa-spinner fa-spin mr-1.5" aria-hidden="true"></i>
            <i v-else class="fas fa-fingerprint mr-1.5" aria-hidden="true"></i>
            {{ $t('使用 Passkey 登录') }}
          </button>
          <button
            v-if="portal.oidcEnabled"
            type="button"
            class="btn btn-indigo login-alt-btn w-full"
            :disabled="loginBusy"
            :aria-busy="oidcLoading"
            @click="handleOIDCLogin"
          >
            <i :class="oidcLoading ? 'fas fa-spinner fa-spin mr-1.5' : 'fas fa-id-badge mr-1.5'" aria-hidden="true"></i>
            <span class="min-w-0 wrap-anywhere">{{ portal.oidcLoginLabel || $t('使用 OIDC 登录') }}</span>
          </button>
        </div>
      </template>

      <div v-if="loginNotice" class="login-slot login-slot-2 login-notice" role="status">
        <i class="fas fa-lock mr-2" aria-hidden="true"></i>{{ $t(loginNotice) }}
      </div>
    </main>

    <footer class="login-slot login-slot-6 login-footer">
      © 2024 - {{ new Date().getFullYear() }} <a href="https://isrvd.rehiy.com" target="_blank" rel="noopener noreferrer" class="login-footer-link">iSrvd</a>. All rights reserved.
    </footer>

    <!-- 空白处按空格触发的 iSrvd 奔跑彩蛋（独立分包） -->
    <LoginRunner />
  </div>
</template>
