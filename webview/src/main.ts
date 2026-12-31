import { createApp } from 'vue'
import { createPinia } from 'pinia'

import App from '@/app.vue'
import router, { setRouterGuard } from '@/router'
import { isHandledRequestError } from '@/service/client'
import { useLocaleStore, usePortal } from '@/stores'
import { initTheme } from '@/helper/theme'

// 导入全局样式
import '@fortawesome/fontawesome-free/css/all.min.css'

// 导入 Tailwind CSS 样式
import './assets/style.css'

// OIDC 回调成功时会跳过 portal.initialize，主题监听统一在入口注册。
initTheme()

// 创建并挂载应用
const app = createApp(App)
// 供组件外共用的状态实例
const pinia = createPinia()

app.use(pinia)

// 已提示的请求错误和主动取消由全局错误处理静默处理。
window.addEventListener('unhandledrejection', event => {
    if (isHandledRequestError(event.reason)) {
        event.preventDefault()
    }
})
// 设置 errorHandler 后 Vue 不再输出默认的 dev 警告（含组件调用栈）与抛错，这里手动补回组件来源
app.config.errorHandler = (error, instance, info) => {
    if (isHandledRequestError(error)) {
        return
    }
    if (import.meta.env.DEV) {
        const source = instance?.$options?.__file || instance?.$options?.name || 'unknown'
        console.error(`Unhandled error during execution of ${info}\n  at <${source}>`, error)
        return
    }
    console.error(`[${info}]`, error)
}

// 设置路由守卫（在 Pinia 初始化之后）
const portal = usePortal()
setRouterGuard(portal.hasPerm, () => !!portal.username && portal.permissionsLoaded)
app.use(router)

// 模板内统一用 $t('中文原文') 取文案，切换语言时自动重渲染
const locale = useLocaleStore()
app.config.globalProperties.$t = locale.t

// 常规登录与 OIDC 回调共用首次语言加载。
void locale.initLocale().then(() => app.mount('#app'))
