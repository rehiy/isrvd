<script lang="ts">
import { CopilotChatConfigurationProvider, CopilotChatInput, CopilotSidebar, useCopilotAction, useCopilotReadable, useFrontendTool, useKeyboardHeight } from '@copilotkit/vue'
import type { CopilotChatLabels, CopilotSidebarWelcomeScreenInputSlotProps } from '@copilotkit/vue'
import { computed, h } from 'vue'
import { Component, Prop, Ref, Setup, Vue, toNative } from 'vue-facing-decorator'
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

    return portal
}

// CopilotKit 将额外属性传给外层容器。自动聚焦前标记原生输入框，退出语音模式后也要标记新元素。
function disableChatAutofill(root: HTMLElement) {
    const input = root.querySelector('textarea')
    if (input && !input.hasAttribute('data-1p-ignore')) {
        input.setAttribute('data-1p-ignore', '')
        input.autocomplete = 'off'
    }
}

@Component({
    components: { CopilotChatConfigurationProvider, CopilotChatInput, CopilotSidebar, InspectorButton, MessageList, SidebarBridge },
    directives: { noAutofill: { beforeMount: disableChatAutofill, updated: disableChatAutofill } },
    expose: [],
})
class CopilotChat extends Vue {
    @Prop({ type: Boolean, default: false }) readonly defaultOpen!: boolean
    @Setup(useChatTools) readonly portal!: ReturnType<typeof usePortal>
    // 整个侧栏避让软键盘，避免消息被输入区盖住。
    @Setup(() => {
        const { isKeyboardOpen, keyboardHeight } = useKeyboardHeight()
        return computed(() => isKeyboardOpen.value ? keyboardHeight.value : 0)
    }) readonly keyboardOffset!: number
    @Ref readonly host!: HTMLElement
    draft = ''

    get pageTitle() {
        const title = this.$route.meta.title
        return typeof title === 'string' && title ? this.$t(title) : 'iSrvd'
    }

    get prompts() {
        return [
            { icon: 'fa-regular fa-compass', text: '这个页面可以做什么？' },
            { icon: 'fas fa-chart-line', text: '查看服务器的资源占用', permission: 'GET /api/monitor/host' },
            { icon: 'fas fa-cubes', text: '检查有没有异常的容器', permission: 'GET /api/docker/containers' },
        ].filter(item => !item.permission || this.portal.hasPerm(item.permission))
    }

    async insertPrompt(text: string) {
        this.draft = this.draft ? `${this.draft}\n${text}` : text
        await this.$nextTick()
        this.host.querySelector('textarea')?.focus()
    }

    // SDK 通过监听器判断操作是否可用，欢迎页即使未启用附件或语音也会提供回调。
    inputEvents(input: CopilotSidebarWelcomeScreenInputSlotProps) {
        return {
            'onUpdate:modelValue': input.onUpdateModelValue,
            onSubmitMessage: input.onSubmitMessage,
            onStop: input.canStop ? input.onStop : undefined,
            onAddFile: input.canAddFile ? input.onAddFile : undefined,
            ...(input.canTranscribe && {
                onStartTranscribe: input.onStartTranscribe,
                onCancelTranscribe: input.onCancelTranscribe,
                onFinishTranscribe: input.onFinishTranscribe,
                onFinishTranscribeWithAudio: input.onFinishTranscribeWithAudio,
            }),
        }
    }

    // SDK 将 labels 声明为英文字面量，运行时接受本地化字符串。
    get chatLabels(): Partial<CopilotChatLabels> {
        const { t } = this.portal
        return {
            chatInputPlaceholder: t('描述问题或任务…'),
            chatInputToolbarSendButtonLabel: t('发送'),
            chatInputToolbarStopButtonLabel: t('停止'),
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
            chatScrollToBottomLabel: t('回到最新消息'),
            sidebarLabel: t('AI 助手'),
            modalHeaderTitle: `iSrvd ${t('AI 助手')}`,
        } as unknown as Partial<CopilotChatLabels>
    }

    unmounted() {
        resetCopilotSession()
    }
}

export default toNative(CopilotChat)
</script>

<template>
  <div
    ref="host"
    class="copilot-chat-host"
    :inert="portal.copilot.sidebarReady && !portal.copilot.sidebarOpen"
    :style="{ '--keyboard-offset': keyboardOffset + 'px' }"
  >
    <CopilotChatConfigurationProvider :labels="chatLabels">
      <CopilotSidebar :default-open="defaultOpen" :width="'var(--side-panel-width)'" :input-value="draft" @input-change="draft = $event">
        <template #welcome-message>
          <section class="w-full max-w-sm shrink-0 py-4">
            <h2 class="empty-state-title text-2xl font-semibold text-slate-800 mb-6 text-center text-balance tracking-tight">
              <i class="fas fa-terminal text-primary-600 mr-2 text-xl" aria-hidden="true"></i>
              {{ $t('想先处理什么？') }}
            </h2>
            <ul class="divide-y divide-slate-100">
              <li v-for="prompt in prompts" :key="prompt.text">
                <button
                  type="button"
                  class="btn btn-ghost w-full h-auto py-3.5 gap-3 text-left font-normal rounded-lg"
                  @click="insertPrompt($t(prompt.text))"
                >
                  <i :class="prompt.icon" class="text-slate-500 w-4" aria-hidden="true"></i>
                  <span class="flex-1">{{ $t(prompt.text) }}</span>
                  <i class="fas fa-arrow-up -rotate-45 text-xs text-slate-400" aria-hidden="true"></i>
                </button>
              </li>
            </ul>
          </section>
        </template>
        <template #input="input">
          <CopilotChatInput
            v-no-autofill
            :model-value="input.modelValue"
            :mode="input.inputMode"
            :is-running="input.isRunning"
            :tools-menu="input.inputToolsMenu"
            v-bind="inputEvents(input)"
            show-disclaimer
            bottom-anchored
          >
            <template v-if="!input.canAddFile && !input.inputToolsMenu.length" #add-menu-button>
              <span class="inline-info title-subtitle px-2" :title="pageTitle">
                <i class="far fa-window-maximize" aria-hidden="true"></i>
                <span class="truncate">{{ pageTitle }}</span>
              </span>
            </template>
          </CopilotChatInput>
        </template>
        <template #message-view="{ messages, isRunning }">
          <MessageList :messages="messages" :is-running="isRunning" />
        </template>
        <template #header="{ title, onClose }">
          <!-- 与 .page-toolbar 等高（py-3 + 44px 标题区），分隔线对齐 -->
          <header class="card-header shrink-0 justify-between border-slate-200">
            <span class="inline-info min-h-11 text-sm font-semibold text-slate-700">
              <i class="far fa-message text-slate-500" aria-hidden="true"></i>
              <span class="truncate">{{ title }}</span>
            </span>
            <div class="action-group-sm">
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
