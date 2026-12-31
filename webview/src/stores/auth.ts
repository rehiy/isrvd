import { defineStore } from 'pinia'
import { ref } from 'vue'

import type { BootstrapData } from '@/service/types'

import { withLocalStorage } from '@/helper/dom'

// 登录凭证、权限与会话状态
export const useAuthStore = defineStore('auth', () => {
    // ─── 状态定义 ───

    const authMode = ref<'jwt' | 'header' | null>(null)
    const token = ref<string | null>(null)
    const sessionVersion = ref(0)
    const username = ref<string | null>(null)
    const permissionsLoaded = ref(false)
    const founder = ref(false)
    const permissions = ref<string[]>([])
    const oidcEnabled = ref(false)
    const oidcLoginLabel = ref('')
    const passkeyEnabled = ref(false)
    const passwordDisabled = ref<boolean | null>(null)
    const headerMode = ref(false)
    const passwordMinLength = ref(6)

    // ─── 操作定义 ───

    // 保存登录结果，账号变化时重置会话；返回凭证是否已写入浏览器存储
    function setAuth(data: { authMode: 'jwt' | 'header'; token: string; username: string }) {
        const changed = authMode.value !== data.authMode || username.value !== data.username || token.value !== (data.token || '')
        authMode.value = data.authMode
        username.value = data.username
        token.value = data.token || ''
        if (changed) {
            resetSession()
        }
        if (data.authMode !== 'jwt') {
            return false
        }
        return withLocalStorage(storage => {
            storage.setItem('app-token', data.token)
            storage.setItem('app-username', data.username)
            return true
        }) ?? false
    }

    // 清除登录凭证
    function clearAuth() {
        authMode.value = null
        token.value = null
        username.value = null
        resetSession()
        withLocalStorage(storage => {
            storage.removeItem('app-token')
            storage.removeItem('app-username')
        })
    }

    // 清除权限并更新会话版本，使旧会话的请求失效
    function resetSession() {
        permissionsLoaded.value = false
        founder.value = false
        permissions.value = []
        sessionVersion.value++
    }

    // apply 将 bootstrap 响应中的 auth 字段写入 store
    function apply(data: BootstrapData) {
        const auth = data.auth

        if (!auth?.username || !auth?.member) {
            clearAuth()
        } else {
            if (auth.mode === 'header') {
                setAuth({ authMode: 'header', token: '', username: auth.username })
            }
            founder.value = auth.member.founder || false
            permissions.value = auth.member.permissions || []
            permissionsLoaded.value = true
        }

        // OIDC / Passkey / 密码登录 配置无论登录状态都更新（放在 clearAuth 之后）
        oidcEnabled.value = auth?.oidcEnabled || false
        oidcLoginLabel.value = auth?.oidcBtnLabel || ''
        passkeyEnabled.value = auth?.passkeyEnabled || false
        passwordDisabled.value = auth?.passwordDisabled ?? null
        headerMode.value = auth?.mode === 'header'
        passwordMinLength.value = auth?.passwordMinLength || 6
    }

    // restoreToken 从 localStorage 恢复 token（冷启动时使用）
    function restoreToken() {
        const saved = withLocalStorage(storage => ({
            token: storage.getItem('app-token'),
            username: storage.getItem('app-username')
        }))
        if (saved?.token && saved.username) {
            setAuth({ authMode: 'jwt', token: saved.token, username: saved.username })
        }
    }

    return {
        // 状态
        authMode,
        token,
        sessionVersion,
        username,
        permissionsLoaded,
        founder,
        permissions,
        oidcEnabled,
        oidcLoginLabel,
        passkeyEnabled,
        passwordDisabled,
        headerMode,
        passwordMinLength,
        // 操作
        setAuth,
        clearAuth,
        restoreToken,
        apply,
    }
})
