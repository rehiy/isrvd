<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { absUrl } from '@/service/client'

import { saveOIDCReturnTarget } from '@/helper/oidc'
import { loginWithPasskey, PasskeyLocalError } from '@/helper/webauthn'

import LocaleSwitch from '@/component/locale-switch.vue'

@Component({
    components: { LocaleSwitch }
})
class Login extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    loading = false
    passkeyLoading = false
    oidcLoading = false
    loginForm = {
        username: '',
        password: ''
    }
    totpForm = {
        code: ''
    }
    twoFactorRequired = false

    // ─── 计算属性 ───
    get loginBusy() {
        return this.loading || this.passkeyLoading || this.oidcLoading
    }

    get passwordLogin() {
        return this.portal.passwordDisabled === false && !this.portal.headerMode
    }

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
    async handleLogin() {
        if (this.loginBusy) {
            return
        }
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

    resetTwoFactor() {
        this.twoFactorRequired = false
        this.totpForm.code = ''
    }

    mounted() {
        window.addEventListener('pageshow', this.resetOIDCLoading)
    }

    unmounted() {
        window.removeEventListener('pageshow', this.resetOIDCLoading)
    }

    resetOIDCLoading() {
        this.oidcLoading = false
    }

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
}

export default toNative(Login)
</script>

<template>
  <div class="min-h-dvh flex items-center justify-center p-6 bg-gradient-to-br from-slate-50 to-slate-100">
    <!-- Background Decoration -->
    <div class="fixed inset-0 overflow-hidden pointer-events-none">
      <div class="absolute -top-40 -right-40 w-80 h-80 rounded-xl bg-primary-300/20 blur-3xl"></div>
      <div class="absolute -bottom-40 -left-40 w-80 h-80 rounded-xl bg-primary-300/20 blur-3xl"></div>
    </div>

    <!-- Login Card -->
    <div class="w-full max-w-md relative animate-fade-in">
      <div class="card p-8">
        <!-- Header -->
        <div class="text-center mb-8">
          <img src="@/assets/logo.svg" alt="iSrvd" class="inline-flex w-28 object-contain my-5 transform hover:scale-105 transition-transform duration-300">
          <h1 class="text-2xl font-bold text-slate-800 mb-2">{{ $t('欢迎回来') }}</h1>
          <p class="text-slate-500">{{ $t('登录到 iSrvd 管理面板') }}</p>
        </div>

        <div class="grid gap-5">
          <form v-if="passwordLogin" class="grid gap-5" @submit.prevent="handleLogin">
            <div>
              <label for="username" class="form-label">
                {{ $t('用户名') }}
              </label>
              <div class="relative">
                <div class="absolute inset-y-0 left-0 pl-4 flex items-center pointer-events-none">
                  <i class="fas fa-user text-slate-400"></i>
                </div>
                <input id="username" v-model="loginForm.username" type="text" required class="input pl-11" :placeholder="$t('请输入用户名')" @input="resetTwoFactor">
              </div>
            </div>

            <div>
              <label for="password" class="form-label">
                {{ $t('密码') }}
              </label>
              <div class="relative">
                <div class="absolute inset-y-0 left-0 pl-4 flex items-center pointer-events-none">
                  <i class="fas fa-lock text-slate-400"></i>
                </div>
                <input id="password" v-model="loginForm.password" type="password" required class="input pl-11" :placeholder="$t('请输入密码')" @input="resetTwoFactor">
              </div>
            </div>

            <div v-if="twoFactorRequired">
              <label for="totp-code" class="form-label">
                {{ $t('二次验证码') }}
              </label>
              <div class="relative">
                <div class="absolute inset-y-0 left-0 pl-4 flex items-center pointer-events-none">
                  <i class="fas fa-shield-halved text-slate-400"></i>
                </div>
                <input id="totp-code" v-model="totpForm.code" type="text" inputmode="numeric" autocomplete="one-time-code" required class="input pl-11" :placeholder="$t('请输入 6 位验证码')">
              </div>
              <p class="form-help">{{ $t('该账户已启用 TOTP 二次验证，请输入认证器 App 中的动态验证码') }}</p>
            </div>

            <button type="submit" :disabled="loginBusy || (twoFactorRequired && !totpForm.code)" :aria-busy="loading" class="btn btn-primary w-full mt-6">
              <i v-if="loading" class="fas fa-spinner fa-spin mr-2"></i>
              <i v-else class="fas fa-sign-in-alt mr-2"></i>
              {{ twoFactorRequired ? $t('验证并登录') : $t('登录') }}
            </button>
          </form>

          <template v-if="thirdPartyLogin">
            <hr v-if="passwordLogin" class="form-divider" />
            <div class="space-y-3">
              <button
                v-if="portal.passkeyEnabled"
                type="button"
                class="btn btn-emerald w-full"
                :disabled="loginBusy"
                :aria-busy="passkeyLoading"
                @click="handlePasskeyLogin"
              >
                <i v-if="passkeyLoading" class="fas fa-spinner fa-spin mr-2"></i>
                <i v-else class="fas fa-fingerprint mr-2"></i>
                {{ $t('使用 Passkey 登录') }}
              </button>
              <button v-if="portal.oidcEnabled" type="button" class="btn btn-indigo w-full" :disabled="loginBusy" :aria-busy="oidcLoading" @click="handleOIDCLogin">
                <i :class="oidcLoading ? 'fas fa-spinner fa-spin mr-2' : 'fas fa-id-badge mr-2'" aria-hidden="true"></i>
                {{ portal.oidcLoginLabel || $t('使用 OIDC 登录') }}
              </button>
            </div>
          </template>

          <div v-if="loginNotice" class="text-center text-slate-400 text-sm py-4">
            <i class="fas fa-lock mr-2"></i>{{ $t(loginNotice) }}
          </div>
        </div>
      </div>

      <!-- Footer -->
      <p class="text-center text-sm text-slate-400 mt-6 flex items-center justify-center gap-2">
        <span>© 2024 - {{ new Date().getFullYear() }} <a href="https://isrvd.rehiy.com" target="_blank">iSrvd</a>. All rights reserved.</span>
        <!-- 语言切换：登录页没有顶部菜单入口 -->
        <LocaleSwitch placement="top" />
      </p>
    </div>
  </div>
</template>
