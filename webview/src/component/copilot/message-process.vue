<script lang="ts">
import type { AssistantMessage, Message, ToolCall, ToolMessage } from '@ag-ui/core'
import { CopilotChatAssistantMessage, useCopilotKit } from '@copilotkit/vue'
import { useId } from 'vue'
import { Component, Prop, Setup, Vue, toNative } from 'vue-facing-decorator'

import { toolResultFailed } from '@/helper/copilot/messages'
import type { AssistantProcess } from '@/helper/copilot/messages'

// 执行前需要用户确认的工具
const approvalTools = new Set(['isrvd_mutation', 'isrvd_terminal'])

@Component({ components: { CopilotChatAssistantMessage }, expose: [] })
class MessageProcess extends Vue {
    @Prop({ type: Object, required: true }) readonly process!: AssistantProcess
    @Prop({ type: Array, required: true }) readonly messages!: Message[]
    @Prop({ type: Map, required: true }) readonly results!: ReadonlyMap<string, ToolMessage>

    @Setup(() => useCopilotKit().executingToolCallIds) readonly executingToolCallIds!: ReadonlySet<string>
    @Setup(useId) readonly detailsID!: string

    expanded = false

    // 本次执行过程中的全部工具调用
    get calls() {
        return this.process.messages.flatMap(message => message.toolCalls ?? [])
    }

    // 是否仍在执行
    get running() {
        return (this.process.active && !this.process.hasAnswer) || this.calls.some(call => this.executingToolCallIds.has(call.id))
    }

    // 工具已全部返回，正在等待模型回答
    get processingResults() {
        return this.process.active && !this.process.hasAnswer && this.calls.length > 0
            && this.calls.every(call => this.results.has(call.id))
    }

    // 是否有调用正在等待用户确认
    get waitingApproval() {
        return this.calls.some(call => this.executingToolCallIds.has(call.id) && this.pendingApproval(call))
    }

    // 是否有调用失败
    get hasFailure() {
        return this.calls.some(call => toolResultFailed(this.results.get(call.id)))
    }

    // 执行过程的状态文案与图标
    get status() {
        if (this.waitingApproval) {
            return { label: '等待确认', icon: 'fa-shield-halved text-amber-600' }
        }
        if (this.running) {
            return { label: '进行中', icon: 'fa-circle-notch fa-spin text-primary-500' }
        }
        if (this.hasFailure) {
            return { label: '含失败或取消记录', icon: 'fa-circle-exclamation text-amber-600' }
        }
        return { label: '流程已结束', icon: 'fa-list-check' }
    }

    // 判断调用是否需要确认且尚未处理
    private pendingApproval(call: ToolCall) {
        return approvalTools.has(call.function.name) && !this.results.has(call.id)
    }

    // 收起时只保留最新消息与待处理的调用
    isVisible(message: AssistantMessage): boolean {
        return this.expanded
            || (!this.process.hasAnswer && message.id === this.process.messages[this.process.messages.length - 1]?.id)
            || (message.toolCalls ?? []).some(call => this.pendingApproval(call) || toolResultFailed(this.results.get(call.id)))
    }
}

export default toNative(MessageProcess)
</script>

<template>
  <section class="copilot-message-process my-3 min-w-0" :aria-label="$t('执行过程')">
    <button
      type="button"
      class="flex items-center gap-2 w-full py-2 text-left text-xs text-slate-500 hover:text-slate-700 rounded-lg focus-visible:outline-2 focus-visible:outline-primary-500"
      :aria-expanded="expanded"
      :aria-controls="detailsID"
      @click="expanded = !expanded"
    >
      <i
        class="fas w-4 text-center flex-shrink-0"
        :class="status.icon"
        aria-hidden="true"
      ></i>
      <span class="font-medium">{{ $t('执行过程') }}</span>
      <span class="min-w-0 flex-1 truncate">{{ calls.length ? $t('{0} 次工具调用', calls.length) : $t('{0} 条进度', process.messages.length) }}</span>
      <span class="flex-shrink-0" :class="{ 'text-amber-600': waitingApproval || hasFailure }">{{ $t(status.label) }}</span>
      <i class="fas text-[10px] flex-shrink-0" :class="expanded ? 'fa-chevron-up' : 'fa-chevron-down'" aria-hidden="true"></i>
    </button>
    <div :id="detailsID" class="space-y-3 border-l border-slate-200 pl-3 ml-2">
      <!-- v-show 保留工具渲染器，折叠/展开不会重挂审批或丢失卡片状态。 -->
      <div v-for="message in process.messages" v-show="isVisible(message)" :key="message.id" class="min-w-0">
        <CopilotChatAssistantMessage :message="message" :messages="messages" :is-running="running" :toolbar-visible="false" />
      </div>
    </div>
    <div v-if="processingResults" class="mt-2 flex items-center gap-2 rounded-lg bg-slate-50 px-3 py-2 text-sm text-slate-700" role="status">
      <span class="spinner h-4 w-4 shrink-0" aria-hidden="true"></span>
      <span>{{ $t('Copilot 正在处理结果…') }}</span>
    </div>
  </section>
</template>
