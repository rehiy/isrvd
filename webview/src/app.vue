<script lang="ts">
import { defineAsyncComponent, markRaw } from 'vue'
import { Component, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import { canAccessRoute } from '@/router'

import api from '@/service/api'

import { NODE_LIST_PERM } from '@/helper/node'
import { consumeOIDCReturnTarget } from '@/helper/oidc'

import ConfirmModal from '@/component/confirm.vue'
import LocaleSwitch from '@/component/locale-switch.vue'
import NavigationBar from '@/component/navigation.vue'
import NotificationManager from '@/component/notification.vue'
import ThemeSwitch from '@/component/theme-switch.vue'
import ToolbarLinks from '@/component/toolbar-links.vue'
import UserMenu from '@/component/user-menu.vue'

import AuthLogin from '@/views/account/login.vue'

// 按需加载节点切换组件
const NodeSwitcher = defineAsyncComponent(() => import('@/component/node-switcher.vue'))

@Component({
    components: { ConfirmModal, NavigationBar, NodeSwitcher, NotificationManager, ToolbarLinks, ThemeSwitch, LocaleSwitch, UserMenu, AuthLogin }
})
class App extends Vue {
    portal = usePortal()

    @Ref readonly headerRef!: HTMLElement
    @Ref readonly mobileMenuButton!: HTMLButtonElement

    sidebarCollapsed = false
    mobileMenuOpen = false
    retrying = false

    assistant: typeof import('@/component/copilot/index.vue')['default'] | null = null
    loadingAssistant = false

    // 浏览器标签页标题，登录前不显示站点名称
    get browserTitle() {
        if (!this.portal.username || !this.portal.permissionsLoaded) {
            return 'iSrvd'
        }
        const title = this.portal.title.trim() || 'iSrvd'
        const page = this.$route.meta.title
        return typeof page === 'string' && page ? `${title} · ${this.$t(page)}` : title
    }

    // 是否可使用 AI 助手
    get hasCopilot() {
        return !!this.portal.username && this.portal.permissionsLoaded
            && this.portal.hasPerm('POST /api/copilot/agui')
    }

    // 是否可切换节点
    get canSwitchNodes() {
        return this.portal.permissionsLoaded && this.portal.hasPerm(NODE_LIST_PERM)
    }

    // 当前页面是否已无权访问
    get shouldRedirect() {
        return this.portal.permissionsLoaded && !canAccessRoute(this.$route, this.portal.hasPerm)
    }

    // 同步浏览器标签页标题
    @Watch('browserTitle', { immediate: true })
    onBrowserTitleChange(title: string) {
        document.title = title
    }

    // 切换账号或权限变化后卸载 AI 助手
    @Watch('portal.sessionVersion')
    @Watch('hasCopilot')
    resetAssistant() {
        this.assistant = null
        this.loadingAssistant = false
    }

    // 无权访问当前页面时返回概览
    @Watch('shouldRedirect', { immediate: true })
    async redirectIfForbidden(shouldRedirect: boolean) {
        if (shouldRedirect) {
            await this.$router.replace('/overview')
        }
    }

    // 移动端菜单关闭后把焦点还给菜单按钮
    @Watch('mobileMenuOpen')
    onMobileMenuChange(open: boolean) {
        if (!open) {
            void this.$nextTick(() => {
                if (this.mobileMenuButton?.getClientRects().length) {
                    this.mobileMenuButton.focus({ preventScroll: true })
                }
            })
        }
    }

    // 启动数据加载失败后重试
    async retryBootstrap() {
        if (this.retrying) {
            return
        }
        this.retrying = true
        try {
            await this.portal.refresh()
        } finally {
            this.retrying = false
        }
    }

    // 切换 Copilot 侧栏；首次使用时才加载组件，会话变化后丢弃加载结果。
    async toggleAssistant() {
        if (!this.hasCopilot || this.loadingAssistant) {
            return
        }
        if (this.assistant) {
            this.portal.copilot.toggleSidebar()
            return
        }
        const session = this.portal.sessionVersion
        this.loadingAssistant = true
        try {
            const module = await import('@/component/copilot/index.vue')
            if (this.hasCopilot && session === this.portal.sessionVersion && !this.mobileMenuOpen) {
                this.assistant = markRaw(module.default)
            }
        } catch {
            if (this.hasCopilot && session === this.portal.sessionVersion) {
                this.portal.showNotification('error', this.$t('加载失败，请刷新重试'))
            }
        } finally {
            if (session === this.portal.sessionVersion) {
                this.loadingAssistant = false
            }
        }
    }

    // 打开移动端菜单，并收起 AI 助手侧栏
    openMobileMenu() {
        if (this.portal.copilot.sidebarOpen) {
            this.portal.copilot.toggleSidebar()
        }
        this.mobileMenuOpen = true
    }

    // 键盘聚焦到被顶栏或工具栏遮挡的控件时，滚动页面使其露出。
    keepFocusVisible(event: FocusEvent) {
        const target = event.target
        const main = event.currentTarget
        if (!(target instanceof HTMLElement) || !(main instanceof HTMLElement)
            || !target.matches(':focus-visible') || target.closest('.page-toolbar')) {
            return
        }
        const toolbar = main.querySelector('.page-toolbar:not(.page-toolbar-static)')
        requestAnimationFrame(() => {
            if (document.activeElement !== target) {
                return
            }
            const top = Math.max(this.headerRef?.getBoundingClientRect().bottom ?? 0, toolbar?.getBoundingClientRect().bottom ?? 0)
            const rect = target.getBoundingClientRect()
            if (rect.top < top && rect.bottom > 0 && top < window.innerHeight) {
                window.scrollBy({ top: rect.top - top - 4, behavior: 'instant' })
            }
        })
    }

    // 处理 OIDC 回调（query 参数中的 oidc_code / oidc_error）
    // 放在 App 入口而非 Login 组件，确保已登录状态下也能处理。
    // 返回 true 表示已处理回调（refresh 已完成或已触发回跳），调用方无需再 initialize。
    async handleOIDCCallback(): Promise<boolean> {
        const params = new URLSearchParams(window.location.search)
        const error = params.get('oidc_error')
        const code = params.get('oidc_code')
        if (!error && !code) {
            return false
        }

        // 立即清除 query，避免刷新时重复处理
        window.history.replaceState({}, document.title, window.location.pathname + window.location.hash)
        const returnTarget = consumeOIDCReturnTarget()

        if (error) {
            this.portal.showNotification('error', this.$t('登录失败'))
            return false
        }

        try {
            const { payload } = await api.accountOIDCExchange({ code: code ?? '' })
            if (!payload?.token) {
                return false
            }
            const persisted = this.portal.setAuth({ authMode: 'jwt', token: payload.token, username: payload.username })
            if (returnTarget && 'href' in returnTarget && persisted) {
                window.location.replace(returnTarget.href)
                return true
            }
            if (returnTarget && 'route' in returnTarget && this.$route.fullPath !== returnTarget.route) {
                await this.$router.replace(returnTarget.route)
            }
            await this.portal.refresh()
            return true
        } catch {
            return false
        }
    }

    async mounted() {
        const oidcHandled = await this.handleOIDCCallback()
        if (!oidcHandled) {
            await this.portal.initialize()
        }
    }
}

export default toNative(App)
</script>

<template>
  <div class="app-shell">
    <!-- 加载状态 -->
    <div v-if="!portal.initialized && !portal.permissionsLoaded && !retrying" class="app-boot-screen" role="status">
      <div class="spinner size-12 motion-reduce:animate-none"></div>
      <span class="absolute top-1/2 mt-10 text-sm text-slate-500">{{ $t('加载中...') }}</span>
    </div>

    <!-- 主内容 -->
    <div v-else-if="portal.username" :key="portal.sessionVersion" class="app-workspace flex min-h-dvh flex-col pt-16">
      <!-- 移动端顶部菜单栏 -->
      <header
        ref="headerRef"
        :inert="mobileMenuOpen"
        class="app-header fixed top-0 left-0 right-0 h-16 translucent-surface backdrop-blur-xl z-30 flex items-center justify-between px-4 transition-all duration-300"
        :class="sidebarCollapsed ? 'lg:left-16' : 'lg:left-64'"
      >
        <!-- 移动端菜单切换按钮 -->
        <button ref="mobileMenuButton" type="button" class="btn-icon btn-icon-slate lg:hidden" :aria-label="$t('展开菜单')" :aria-expanded="mobileMenuOpen" aria-controls="app-navigation" @click="openMobileMenu">
          <i class="fas fa-bars text-slate-600"></i>
        </button>

        <!-- 工具栏按钮区域 -->
        <ToolbarLinks />

        <!-- 用户信息 -->
        <div class="flex items-center gap-1">
          <button
            v-if="hasCopilot"
            type="button"
            :title="$t('AI 助手')"
            :aria-label="$t('AI 助手')"
            :aria-expanded="portal.copilot.sidebarOpen"
            :disabled="loadingAssistant || (!!assistant && !portal.copilot.sidebarReady)"
            :aria-busy="loadingAssistant"
            class="btn btn-ghost px-4 py-2 text-sm gap-2"
            :class="portal.copilot.sidebarOpen
              ? 'text-primary-600 bg-primary-50 hover:bg-primary-100'
              : 'text-slate-600 hover:text-primary-600 hover:bg-primary-50'"
            @click="toggleAssistant"
          >
            <i :class="loadingAssistant ? 'fas fa-spinner fa-spin' : 'fas fa-wand-magic-sparkles'"></i>
            <span class="hidden sm:inline">{{ $t('AI 助手') }}</span>
          </button>
          <NodeSwitcher v-if="canSwitchNodes" />
          <div class="hidden sm:block w-px h-5 bg-slate-200 mx-1"></div>
          <!-- 主题与语言切换：头部独立入口，所有认证模式统一 -->
          <ThemeSwitch />
          <LocaleSwitch />
          <UserMenu />
        </div>
      </header>

      <NavigationBar v-model:mobile-open="mobileMenuOpen" v-model:collapsed="sidebarCollapsed" />
      <main :inert="mobileMenuOpen" class="app-main min-w-0 grow transition-all duration-300 lg:border-l" :class="[sidebarCollapsed ? 'lg:ml-16' : 'lg:ml-64', { 'md:mr-[var(--side-panel-width)]': portal.copilot.sidebarOpen }]" @focusin="keepFocusVisible">
        <router-view v-if="portal.permissionsLoaded && !shouldRedirect" v-slot="{ Component, route }">
          <component :is="Component" :key="Object.keys(route.params).length ? route.path : undefined" />
        </router-view>
        <div v-else-if="!portal.permissionsLoaded" class="empty-state">
          <p class="text-slate-500">{{ $t('加载失败') }}</p>
          <button type="button" class="btn btn-secondary" :aria-busy="retrying" :disabled="retrying" @click="retryBootstrap">
            <i :class="retrying ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('重试') }}
          </button>
        </div>
      </main>
    </div>

    <!-- 登录页面 -->
    <AuthLogin v-else />

    <component :is="assistant" v-if="hasCopilot && assistant" :key="'copilot-' + portal.sessionVersion" />
    <NotificationManager />
    <ConfirmModal />
  </div>
</template>
