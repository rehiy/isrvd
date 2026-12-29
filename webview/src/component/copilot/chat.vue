<script lang="ts">
import { CopilotChatConfigurationProvider, CopilotSidebar, useCopilotAction, useCopilotReadable, useFrontendTool } from '@copilotkit/vue'
import type { CopilotChatLabels } from '@copilotkit/vue'
import { h } from 'vue'
import { Component, Prop, Setup, Vue, toNative } from 'vue-facing-decorator'
import { useRoute } from 'vue-router'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { copilotSessionSignal, executeCopilotAPI, httpError, previewCopilotAPICall, registerCopilotAPILookup, resetCopilotSession } from '@/helper/copilot/api'
import type { CopilotAPIArgs } from '@/helper/copilot/api'
import { blobRead } from '@/helper/copilot/blob'
import { systemInstruction, getPageInstruction } from '@/helper/copilot/instructions'
import { sanitizeCopilotValue } from '@/helper/copilot/sanitize'

import InspectorButton from '@/component/copilot/inspector-button.vue'
import MessageList from '@/component/copilot/message-list.vue'
import SidebarBridge from '@/component/copilot/sidebar-bridge.vue'
import { useTerminalTool } from '@/component/copilot/terminal-tool'
import ToolCard from '@/component/copilot/tool-card.vue'
import ToolProgress from '@/component/copilot/tool-progress.vue'

function useChatTools() {
    const portal = usePortal()
    const { t } = portal
    const route = useRoute()
    useTerminalTool()

    // ─── 页面上下文 ───

    useCopilotReadable({ description: '当前页面功能说明', get value() { return getPageInstruction(route.fullPath || '/') } })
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
                return httpError(e instanceof Error ? e : new Error(t('查阅 API 文档失败')))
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

    const apiApprovalPreviews = new Map<string, ReturnType<typeof buildAPICardPreview>>()

    function buildAPICardPreview(args: Partial<CopilotAPIArgs> | undefined, approval: boolean) {
        const preview = previewCopilotAPICall(args ?? {})
        const node = portal.currentNodeId
        const nodeName = node && (portal.nodes.find(item => item.id === node)?.name || node)
        const query = preview.query
        const parameters = [['Query', query && Object.keys(query).length ? query : undefined], ['Body', preview.body]] as const
        return {
            target: `${nodeName ? `[${nodeName}] ` : ''}${preview.path || args?.callRef || t('等待调用引用')}`,
            badge: preview.method,
            previewError: approval ? preview.error : undefined,
            notice: approval ? '此请求会修改服务器状态，请确认后执行。' : undefined,
            parameters: approval ? parameters.flatMap(([label, value]) => value === undefined
                ? [] : [{ label, value: JSON.stringify(sanitizeCopilotValue(value), null, 2) }]) : [],
        }
    }

    function renderAPICard({ args, status, result, respond, toolCallId }: {
        args?: Partial<CopilotAPIArgs>
        status: string
        toolCallId: string
        result?: unknown
        respond?: (result: unknown) => Promise<void>
    }, approval = false) {
        const preview = (approval ? apiApprovalPreviews.get(toolCallId) : undefined) ?? buildAPICardPreview(args, approval)
        if (approval && respond) {
            apiApprovalPreviews.set(toolCallId, preview)
        }
        return h(ToolCard, {
            key: toolCallId, status, result, ...preview,
            onApprove: respond && (async () => {
                const result = await executeCopilotAPI({ callRef: args?.callRef ?? '', arguments: args?.arguments }, 'mutation')
                await respond(result)
            }),
            onCancel: respond && (() => respond({ success: false, canceled: true, message: t('用户取消了操作') })),
        })
    }

    useFrontendTool({
        name: 'isrvd_api',
        description:
            '使用 lookup_api 返回的 callRef 查询资源，仅执行该引用绑定的 GET 操作。' +
            '禁止自行填写或猜测 HTTP 方法和路径；callRef 不存在或过期时重新查阅。禁止用于读取密钥类配置。' +
            '返回结果过大时会自动暂存并返回 blobId，请改用 result_read 按需读取，不要重复调用原接口拉全量。',
        parameters: isrvdAPIParameters,
        handler: args => executeCopilotAPI(args, 'query'),
        render: renderAPICard,
    })

    useCopilotAction({
        name: 'isrvd_mutation',
        description:
            '使用 lookup_api 返回的 callRef 执行该引用绑定的写操作。禁止自行填写或猜测 HTTP 方法和路径；' +
            'callRef 不存在或过期时重新查阅。调用后会显示解析后的真实目标和脱敏参数，只有用户确认才会执行。',
        parameters: isrvdAPIParameters,
        renderAndWaitForResponse: (props: Parameters<typeof renderAPICard>[0]) => renderAPICard(props, true),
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

    return t
}

@Component({
    components: { CopilotChatConfigurationProvider, CopilotSidebar, InspectorButton, MessageList, SidebarBridge },
    expose: [],
})
class CopilotChat extends Vue {
    @Prop({ type: Boolean, default: false }) readonly defaultOpen!: boolean
    @Setup(useChatTools) readonly t!: ReturnType<typeof useChatTools>

    // SDK 将 labels 声明为英文字面量，运行时接受本地化字符串。
    get chatLabels(): Partial<CopilotChatLabels> {
        const { t } = this
        return {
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
        } as unknown as Partial<CopilotChatLabels>
    }

    unmounted() {
        resetCopilotSession()
    }
}

export default toNative(CopilotChat)
</script>

<template>
  <div class="copilot-chat-host">
    <CopilotChatConfigurationProvider :labels="chatLabels">
      <CopilotSidebar :default-open="defaultOpen" :width="'var(--side-panel-width)'">
        <template #message-view="{ messages, isRunning }">
          <MessageList :messages="messages" :is-running="isRunning" />
        </template>
        <template #header="{ title, onClose }">
          <!-- 与 .page-toolbar 等高（py-3 + 44px 标题区），分隔线对齐 -->
          <header class="flex items-center justify-between px-4 py-3 border-b border-slate-200">
            <span class="flex min-h-11 items-center truncate text-sm font-semibold text-slate-700">{{ title }}</span>
            <div class="flex items-center gap-1">
              <InspectorButton />
              <button type="button" :title="$t('关闭助手')" :aria-label="$t('关闭助手')" class="btn-icon-sm" @click="onClose">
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
