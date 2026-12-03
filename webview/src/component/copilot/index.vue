<script setup lang="ts">
import { HttpAgent } from '@ag-ui/client'
import { CopilotKitProvider } from '@copilotkit/vue'

import { usePortal } from '@/stores'

import { absUrl } from '@/service/client'

import Chat from '@/component/copilot/chat.vue'

const portal = usePortal()

// HttpAgent 直连后端 /api/copilot/agui，不经 CopilotKit 的 Node 运行时。
// Provider 必须在应用根同步挂载：composable 的 provide/inject 依赖它，
// 异步加载会导致子树注入失败而整页崩溃。
const agents = { default: new HttpAgent({ url: absUrl('copilot/agui') }) }

function requestHeaders(): Record<string, string> {
    const headers: Record<string, string> = { 'Accept-Language': portal.locale }
    if (portal.token) {
        headers.Authorization = `Bearer ${portal.token}`
    }
    return headers
}

function onError(event: { error: Error }) {
    console.error('[copilot]', event.error)
}
</script>

<template>
  <CopilotKitProvider :self-managed-agents="agents" :headers="requestHeaders()" :on-error="onError">
    <Chat />
  </CopilotKitProvider>
</template>
