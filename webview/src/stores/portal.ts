import { defineStore, storeToRefs } from 'pinia'
import { watch } from 'vue'

import api from '@/service/api'
import { interceptors } from '@/service/client'

import { nodeLocation } from '@/helper/node'

import { useAuthStore } from './auth'
import { useConfigStore } from './config'
import { useCopilotStore } from './copilot'
import { useLocaleStore } from './locale'
import { useNodeStore } from './node'
import { useSystemStore } from './system'
import { useUIStore } from './ui'

/**
 * Portal Store - 统一入口
 *
 * 组合 auth、system、ui、node、locale、copilot 等子 store，提供统一的访问接口。
 * 主要职责：
 * 1. 调用 /overview/bootstrap，将数据分发到 auth/system store
 * 2. 注册 axios 拦截器
 * 3. 提供统一的访问入口，隔离内部实现
 */
export const usePortalStore = defineStore('portal', () => {
    // ─── 引用子 Store ───

    const authStore = useAuthStore()
    const systemStore = useSystemStore()
    const uiStore = useUIStore()
    const nodeStore = useNodeStore()
    const localeStore = useLocaleStore()
    const copilotStore = useCopilotStore()
    watch(() => authStore.sessionVersion, () => {
        nodeStore.reset()
        useConfigStore().reset()
        copilotStore.terminal = null
        uiStore.closeConfirm()
    }, { flush: 'sync' })

    // ─── 分发启动数据到子 store ───

    let bootstrapRequest = 0

    // 恢复登录凭证并加载启动数据
    async function initialize() {
        authStore.restoreToken()
        await loadBootstrap(true)
    }

    // 加载启动数据，忽略过期或已切换账号的响应
    async function loadBootstrap(clearOnEmpty = false, afterConfigSave = false) {
        systemStore.initialized = false
        const request = ++bootstrapRequest
        const sessionVersion = authStore.sessionVersion
        const isLatest = () => request === bootstrapRequest
        const isCurrent = () => isLatest() && authStore.sessionVersion === sessionVersion
        try {
            const res = await api.overviewBootstrap(afterConfigSave)
            if (!isCurrent()) {
                return false
            }
            if (res?.payload) {
                systemStore.apply(res.payload)
                authStore.apply(res.payload)
                return true
            } else if (clearOnEmpty) {
                clearAuth()
            }
        } catch (e) {
            if (isCurrent()) {
                console.error('Portal bootstrap failed:', e)
            }
        } finally {
            if (isLatest()) {
                systemStore.initialized = true
            }
        }
        return false
    }

    // ─── 登出：清理认证并重置页面级配置草稿（避免残留未提交的密钥）───

    // 清除登录状态与站点标题
    function clearAuth() {
        authStore.clearAuth()
        systemStore.initialized = true
        systemStore.title = ''
    }

    // 退出登录并重新加载登录页所需信息
    function logout() {
        clearAuth()
        authStore.passwordDisabled = null
        return loadBootstrap()
    }

    // ─── 权限检查（组合 auth 和 system）───

    // 判断当前账号的权限，同时检查对应服务是否可用
    function hasPerm(module: string): boolean {
        return systemStore.hasPerm(module, authStore.founder, authStore.permissions)
    }

    // 受管机的模块可用性由目标机自己报告，不能用中控 Docker 的探活结果过滤远端路由。
    function hasRouteGrant(route: string): boolean {
        return authStore.permissionsLoaded && (authStore.founder || authStore.permissions.includes(route))
    }

    // ─── 注册 Axios 拦截器 ───

    interceptors(authStore, {
        showNotification: uiStore.showNotification,
        clearAuth,
    })

    // ─── 导出统一接口 ───

    const authRefs = storeToRefs(authStore)
    const systemRefs = storeToRefs(systemStore)
    const uiRefs = storeToRefs(uiStore)
    const nodeRefs = storeToRefs(nodeStore)
    const localeRefs = storeToRefs(localeStore)

    return {
        // Portal 方法
        initialize,
        refresh: () => loadBootstrap(),
        refreshAfterConfigSave: () => loadBootstrap(false, true),

        // Auth Store 状态（响应式）
        authMode: authRefs.authMode,
        token: authRefs.token,
        sessionVersion: authRefs.sessionVersion,
        username: authRefs.username,
        permissionsLoaded: authRefs.permissionsLoaded,
        founder: authRefs.founder,
        permissions: authRefs.permissions,
        oidcEnabled: authRefs.oidcEnabled,
        oidcLoginLabel: authRefs.oidcLoginLabel,
        passkeyEnabled: authRefs.passkeyEnabled,
        passwordDisabled: authRefs.passwordDisabled,
        headerMode: authRefs.headerMode,
        passwordMinLength: authRefs.passwordMinLength,
        // Auth Store 方法
        setAuth: authStore.setAuth,
        clearAuth,
        logout,

        // System Store 状态（响应式）
        initialized: systemRefs.initialized,
        title: systemRefs.title,
        serviceAvailability: systemRefs.serviceAvailability,
        toolbarLinks: systemRefs.toolbarLinks,
        marketplaceUrl: systemRefs.marketplaceUrl,
        openapiEnabled: systemRefs.openapiEnabled,
        maxEditSize: systemRefs.maxEditSize,
        // System Store 方法
        hasPerm,
        hasRouteGrant,

        // Node Store 状态（响应式，仅中控模式有数据）；currentNodeId 取自页面路径，整页切换节点，不会变化
        currentNodeId: nodeLocation().id,
        nodes: nodeRefs.nodes,
        nodesLoading: nodeRefs.loading,
        nodesFetching: nodeRefs.fetching,
        nodesLoadFailed: nodeRefs.loadFailed,
        // Node Store 方法
        nodeLoad: nodeStore.load,
        nodeRefreshAfterWrite: nodeStore.refreshAfterWrite,
        nodePoll: nodeStore.poll,

        // UI Store 状态（响应式）
        notifications: uiRefs.notifications,
        confirm: uiRefs.confirm,
        // UI Store 方法
        showNotification: uiStore.showNotification,
        clearNotification: uiStore.clearNotification,
        showConfirm: uiStore.showConfirm,
        closeConfirm: uiStore.closeConfirm,
        handleConfirm: uiStore.handleConfirm,

        // Locale Store 状态（响应式）
        locale: localeRefs.locale,
        localeMeta: localeRefs.meta,
        locales: localeStore.locales,
        // Locale Store 方法
        setLocale: localeStore.setLocale,
        t: localeStore.t,

        copilot: copilotStore,
    }
})
