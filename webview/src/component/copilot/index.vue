<script lang="ts">
import '@copilotkit/vue/styles.css'
import { HttpAgent } from '@ag-ui/client'
import { CopilotKitProvider } from '@copilotkit/vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import { absUrl } from '@/service/client'

import Chat from '@/component/copilot/chat.vue'

@Component({ components: { CopilotKitProvider, Chat }, expose: [] })
class CopilotRoot extends Vue {
    @Setup(() => usePortal()) readonly portal!: ReturnType<typeof usePortal>

    // HttpAgent 直连后端 /api/copilot/agui，不经 CopilotKit 的 Node 运行时。
    // 在 setup 中同步创建原生实例，避免被类组件的响应式 data 深层代理。
    @Setup(() => ({ default: new HttpAgent({ url: absUrl('copilot/agui') }) }))
    readonly agents!: { default: HttpAgent }

    // 对话请求的语言与认证头
    requestHeaders(): Record<string, string> {
        const headers: Record<string, string> = { 'Accept-Language': this.portal.locale }
        if (this.portal.token) {
            headers.Authorization = `Bearer ${this.portal.token}`
        }
        return headers
    }

    // 记录并提示对话错误
    onError(event: { error: Error }) {
        console.error('[copilot]', event.error)
        this.portal.showNotification('error', this.portal.t('Copilot 未能生成回复，请检查模型配置或稍后再试。'))
    }
}

export default toNative(CopilotRoot)
</script>

<template>
  <CopilotKitProvider :self-managed-agents="agents" :headers="requestHeaders()" :on-error="onError">
    <Chat default-open />
  </CopilotKitProvider>
</template>
