<!-- eslint-disable vue/multi-word-component-names -->
<script setup lang="ts">
import { CopilotChatConfigurationProvider, CopilotSidebar, useCopilotAction, useCopilotReadable, useFrontendTool } from '@copilotkit/vue'
import type { CopilotChatLabels } from '@copilotkit/vue'
import { computed, h, onUnmounted } from 'vue'
import { useRoute } from 'vue-router'

import { useLocaleStore } from '@/stores'

import api from '@/service/api'

import { copilotSessionSignal, executeCopilotAPI, registerCopilotAPILookup, resetCopilotSession } from '@/helper/copilot/api'
import { blobRead } from '@/helper/copilot/blob'
import { systemInstruction, getPageInstruction } from '@/helper/copilot/instructions'

import APICard from '@/component/copilot/api-card.vue'
import InspectorButton from '@/component/copilot/inspector-button.vue'
import MessageList from '@/component/copilot/message-list.vue'
import SidebarBridge from '@/component/copilot/sidebar-bridge.vue'
import ToolProgress from '@/component/copilot/tool-progress.vue'

const t = useLocaleStore().t
const route = useRoute()

// ─── 页面上下文 ───

const pageInstruction = computed(() => getPageInstruction(route.fullPath || '/'))

useCopilotReadable(
    { description: '当前页面功能说明', value: pageInstruction.value },
    [pageInstruction],
)
useCopilotReadable({ description: 'iSrvd 助手系统提示', value: systemInstruction.trim() })

// ─── 前端工具 ───

useFrontendTool({
    name: 'lookup_api',
    description:
        '查阅 iSrvd 官方 OpenAPI。调用 isrvd_api 或 isrvd_mutation 前必须先查并使用返回的 callRef。' +
        '不传参数返回模块目录；tag 或 q 返回接口列表；path + method 返回字段。仅支持的接口带 callRef，其余按 toolUnsupportedReason 说明操作。',
    parameters: [
        { name: 'tag', type: 'string', description: '模块标签，如 docker、swarm、apisix、caddy、compose、cron、account、system、filer、ssh、overview、shell、copilot', required: false },
        { name: 'q', type: 'string', description: '关键词，匹配路径、摘要、operationId', required: false },
        { name: 'path', type: 'string', description: 'API 路径，如 docker/containers 或 /docker/container/{id}', required: false },
        { name: 'method', type: 'string', description: 'HTTP 方法：get / post / put / patch / delete', required: false },
    ],
    handler: async ({ tag, q, path, method }) => {
        const signal = copilotSessionSignal()
        try {
            const res = await api.copilotCatalog({
                tag: tag || undefined,
                q: q || undefined,
                path: path || undefined,
                method: method || undefined,
            }, signal)
            if (signal.aborted) {
                return { success: false, canceled: true }
            }
            return { success: res?.success ?? true, message: res?.message ?? '', payload: registerCopilotAPILookup(res?.payload ?? null) }
        } catch (e) {
            if (signal.aborted) {
                return { success: false, canceled: true }
            }
            return { success: false, message: e instanceof Error ? e.message : t('查阅 API 文档失败') }
        }
    },
    render: (props: unknown) => h(ToolProgress, { ...(props as Record<string, unknown>), label: '查阅接口文档' }),
})

const isrvdAPIParameters = [
    { name: 'callRef' as const, type: 'string' as const, description: 'lookup_api 返回的会话级调用引用，禁止自行生成', required: true },
    {
        name: 'arguments' as const,
        type: 'string' as const,
        description: '业务参数 JSON 字符串，结构为 {"path":{},"query":{},"body":{}}；只填写 lookup_api 声明的字段',
        required: false,
    },
]

const renderAgentAPICard = (props: unknown, approval = false) =>
    h(APICard, { ...(props as Record<string, unknown>), approval })

useFrontendTool({
    name: 'isrvd_api',
    description:
        '使用 lookup_api 返回的 callRef 查询资源，仅执行该引用绑定的 GET 操作。' +
        '禁止自行填写或猜测 HTTP 方法和路径；callRef 不存在或过期时重新查阅。禁止用于读取密钥类配置。' +
        '返回结果过大时会自动暂存并返回 blobId，请改用 result_read 按需读取，不要重复调用原接口拉全量。',
    parameters: isrvdAPIParameters,
    handler: args => executeCopilotAPI(args, 'query'),
    render: (props: unknown) => renderAgentAPICard(props),
})

useCopilotAction({
    name: 'isrvd_mutation',
    description:
        '使用 lookup_api 返回的 callRef 执行该引用绑定的写操作。禁止自行填写或猜测 HTTP 方法和路径；' +
        'callRef 不存在或过期时重新查阅。调用后会显示解析后的真实目标和脱敏参数，只有用户确认才会执行。',
    parameters: isrvdAPIParameters,
    renderAndWaitForResponse: (props: unknown) => renderAgentAPICard(props, true),
})

// 大结果读取：API 工具返回 truncated 时，按 blobId 从本会话内存中提取所需部分
useFrontendTool({
    name: 'result_read',
    description:
        '读取 API 工具暂存的大结果。blobId 必填；path 可选，提取子字段' +
        '（支持 .key、[0]、[-1]，如 [-1].data.system.memoryUsed）；' +
        'offset/limit 可选，按字符分段读取原文（limit 最大 8000）。',
    parameters: [
        { name: 'blobId', type: 'string', description: 'API 工具返回的暂存 ID', required: true },
        { name: 'path', type: 'string', description: '字段路径，如 [-1].data.system.memoryUsed', required: false },
        { name: 'offset', type: 'number', description: '分段读取的起始字符位置，默认 0', required: false },
        { name: 'limit', type: 'number', description: '分段读取的字符数，默认 4000，最大 8000', required: false },
    ],
    handler: (p: { blobId?: unknown; path?: unknown; offset?: number; limit?: number }) =>
        blobRead(String(p.blobId ?? ''), { path: p.path ? String(p.path) : undefined, offset: p.offset, limit: p.limit }),
    render: (props: unknown) => h(ToolProgress, { ...(props as Record<string, unknown>), label: '读取查询结果' }),
})

// CopilotKit 1.70 将 labels 类型声明为英文字面量，运行时实际接受任意字符串。
// 用 unknown 只绕过上游类型限制，不改变配置结构；文案以中文为 key，随语言切换重算。
const chatLabels = computed(() => ({
    chatInputPlaceholder: t('请输入消息...'),
    chatInputToolbarStartTranscribeButtonLabel: t('语音输入'),
    chatInputToolbarCancelTranscribeButtonLabel: t('取消语音输入'),
    chatInputToolbarFinishTranscribeButtonLabel: t('完成语音输入'),
    chatInputToolbarAddButtonLabel: t('添加图片或文件'),
    chatInputToolbarToolsButtonLabel: t('工具'),
    assistantMessageToolbarCopyCodeLabel: t('复制代码'),
    assistantMessageToolbarCopyCodeCopiedLabel: t('已复制'),
    assistantMessageToolbarCopyMessageLabel: t('复制消息'),
    assistantMessageToolbarThumbsUpLabel: t('有帮助'),
    assistantMessageToolbarThumbsDownLabel: t('没帮助'),
    assistantMessageToolbarReadAloudLabel: t('朗读'),
    assistantMessageToolbarRegenerateLabel: t('重新生成'),
    userMessageToolbarCopyMessageLabel: t('复制消息'),
    userMessageToolbarEditMessageLabel: t('编辑消息'),
    chatDisclaimerText: t('AI 可能出错，请核实重要信息。'),
    chatToggleOpenLabel: t('打开聊天'),
    chatToggleCloseLabel: t('关闭聊天'),
    modalHeaderTitle: t('Chat iSrvd'),
    welcomeMessageText: t('你好，我能帮你做什么？'),
}) as unknown as Partial<CopilotChatLabels>)

// 卸载时释放会话级 API 调用引用。
onUnmounted(() => {
    resetCopilotSession()
})
</script>

<template>
  <div class="copilot-chat-host">
    <CopilotChatConfigurationProvider :labels="chatLabels">
      <CopilotSidebar :default-open="false">
        <template #message-view="{ messages, isRunning }">
          <MessageList :messages="messages" :is-running="isRunning" />
        </template>
        <template #header="{ title, onClose }">
          <header class="flex items-center justify-between px-4 py-3 border-b border-slate-200">
            <span class="text-sm font-semibold text-slate-700 truncate">{{ title }}</span>
            <div class="flex items-center gap-1">
              <InspectorButton />
              <button type="button" :title="$t('关闭助手')" :aria-label="$t('关闭助手')" class="btn btn-icon btn-icon-slate" @click="onClose">
                <i class="fas fa-xmark"></i>
              </button>
            </div>
          </header>
        </template>
        <!-- 开合控制转存到 store，按钮由顶栏渲染，避免 z-1200 的侧栏盖住 header -->
        <template #toggle-button="{ isOpen, toggle }">
          <SidebarBridge :is-open="isOpen" :toggle="toggle" />
        </template>
      </CopilotSidebar>
    </CopilotChatConfigurationProvider>
  </div>
</template>

<style scoped>
.copilot-chat-host {
    display: contents;
}

.copilot-chat-host :deep(aside[data-copilot-sidebar]) {
    top: 4rem;
    height: calc(100vh - 4rem);
    height: calc(100dvh - 4rem);
}

/* 固定单行三列，避免 compact/expanded 切换引起输入框高度振荡。 */
@media (min-width: 768px) {
    .copilot-chat-host :deep([data-testid='copilot-chat-input-shell'] [data-layout]) {
        grid-template-columns: auto minmax(0, 1fr) auto !important;
        grid-template-rows: auto !important;
        align-items: center !important;
    }

    .copilot-chat-host :deep([data-testid='copilot-chat-input-shell'] [data-layout] > :nth-child(1)),
    .copilot-chat-host :deep([data-testid='copilot-chat-input-shell'] [data-layout] > :nth-child(2)),
    .copilot-chat-host :deep([data-testid='copilot-chat-input-shell'] [data-layout] > :nth-child(3)) {
        grid-row-start: 1 !important;
    }

    .copilot-chat-host :deep([data-testid='copilot-chat-input-shell'] [data-layout] > :nth-child(1)) {
        grid-column: 1 !important;
    }

    .copilot-chat-host :deep([data-testid='copilot-chat-input-shell'] [data-layout] > :nth-child(2)) {
        grid-column: 2 !important;
    }

    .copilot-chat-host :deep([data-testid='copilot-chat-input-shell'] [data-layout] > :nth-child(3)) {
        grid-column: 3 !important;
    }

    .copilot-chat-host :deep([data-testid='copilot-chat-input-shell'] textarea) {
        padding-left: 1.25rem !important;
        padding-right: 1.25rem !important;
    }
}
</style>
