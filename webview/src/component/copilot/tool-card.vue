<script lang="ts">
import { CopilotChatSuggestionPill } from '@copilotkit/vue'
import { useId } from 'vue'
import { Component, Prop, Ref, Setup, Vue, toNative } from 'vue-facing-decorator'

import { bindCardAutoCollapse } from '@/helper/copilot/card-scroll'
import { sanitizeCopilotValue as sanitizeValue } from '@/helper/copilot/sanitize'

type ToolStatus = 'inProgress' | 'executing' | 'complete'
type ApprovalAction = 'approve' | 'cancel'

interface ResourceItem {
    title: string
    subtitle: string
}

interface ResourceRow {
    key: string
    value: string
}

@Component({ components: { CopilotChatSuggestionPill }, expose: [] })
class ToolCard extends Vue {
    @Prop({ type: String, default: 'inProgress' }) readonly status!: ToolStatus
    @Prop({ type: null }) readonly result?: unknown
    @Prop({ type: String }) readonly resultTitle?: string
    @Prop({ type: String, default: '' }) readonly target!: string
    @Prop({ type: String, default: '' }) readonly badge!: string
    @Prop({ type: String, default: '' }) readonly notice!: string
    @Prop({ type: String }) readonly waitingText?: string
    @Prop({ type: String, default: '' }) readonly previewError!: string
    @Prop({ type: String }) readonly previewText?: string
    @Prop({ type: Array, default: () => [] }) readonly parameters!: { label: string; value: string }[]
    @Prop({ type: String, default: '确认执行' }) readonly approveLabel!: string
    @Prop({ type: Function }) readonly onApprove?: () => void | Promise<void>
    @Prop({ type: Function }) readonly onCancel?: () => void | Promise<void>

    @Ref readonly cardRef?: HTMLElement

    @Setup(useId) readonly bodyID!: string

    pendingAction: ApprovalAction | null = null
    responded = false
    localError = ''
    expanded = true
    private manuallyExpanded = false
    private unbindAutoCollapse?: () => void

    // 是否正在等待用户确认
    get waitingApproval() {
        return this.status === 'executing' && !!this.onCancel
    }

    // 请求方法标签的配色
    get badgeClass() {
        return this.badge === 'DELETE' ? 'bg-red-50 text-red-700'
            : this.waitingApproval ? 'bg-amber-50 text-amber-700' : 'bg-blue-50 text-blue-700'
    }

    // 按执行状态和结果选择卡片标题。
    get cardTitle() {
        if (this.waitingApproval) {
            return '等待确认'
        }
        if (this.status === 'inProgress') {
            return '正在准备操作'
        }
        if (this.status === 'executing') {
            return this.waitingText ?? (this.badge === 'GET' ? '正在查询资源' : '正在执行操作…')
        }
        if (this.resultCanceled) {
            return '操作已取消'
        }
        if (this.resultTitle) {
            return this.resultTitle
        }
        if (this.resultUntracked) {
            return '命令已发送'
        }
        return this.resultSuccess ? '操作完成' : '操作失败'
    }

    // 解析后的工具结果
    private get parsedResult() {
        return parseResult(this.result)
    }

    // 对象形式的工具结果
    private get resultRecord() {
        const result = this.parsedResult
        return isRecord(result) ? result : null
    }

    // 工具是否执行成功
    get resultSuccess() {
        return this.resultRecord?.success !== false
    }

    // 用户是否取消了执行
    get resultCanceled() {
        return this.resultRecord?.canceled === true
    }

    // 命令已发送但未取得执行结果
    get resultUntracked() {
        return this.resultRecord?.untracked === true
    }

    // 工具结果中的提示信息
    get resultMessage() {
        const message = this.resultRecord?.message
        return typeof message === 'string' ? message : ''
    }

    // 脱敏后的结果数据
    get payload() {
        const result = this.resultRecord
        if (!result) {
            return sanitizeValue(this.parsedResult)
        }
        if ('payload' in result) {
            return sanitizeValue(result.payload)
        }

        const rest = Object.fromEntries(
            Object.entries(result).filter(([key]) => !['success', 'message', 'canceled', 'untracked'].includes(key) && (key !== 'output' || this.output === undefined)),
        )
        return Object.keys(rest).length ? sanitizeValue(rest) : null
    }

    // 列表结果的前几项摘要
    get resourceItems(): ResourceItem[] {
        const payload = this.payload
        if (!Array.isArray(payload)) {
            return []
        }
        return payload.slice(0, 6).map((item, index) => formatResourceItem(item, index))
    }

    // 对象结果的前几个字段
    get resourceRows(): ResourceRow[] {
        const payload = this.payload
        if (!isRecord(payload)) {
            return []
        }
        return Object.entries(payload).slice(0, 10).map(([key, value]) => ({
            key,
            value: formatValue(value),
        }))
    }

    // 单值结果的文本
    get resourceText() {
        const payload = this.payload
        if (payload === null || payload === undefined || Array.isArray(payload) || isRecord(payload)) {
            return ''
        }
        return formatValue(payload)
    }

    // 命令输出，已脱敏
    get output() {
        const output = this.resultRecord?.output
        return typeof output === 'string' ? String(sanitizeValue(output)) : undefined
    }

    // 是否不可取消
    get cancelDisabled() {
        return !this.waitingApproval || !!this.pendingAction || this.responded
    }

    // 是否不可确认
    get approveDisabled() {
        return this.cancelDisabled || !!this.previewError || !this.onApprove
    }

    // 切换展开，并记住用户的选择
    toggleExpanded() {
        this.expanded = !this.expanded
        this.manuallyExpanded = this.expanded
    }

    // 执行批准或取消操作，批准后不允许在同一卡片重复执行。
    async submit(action: ApprovalAction) {
        const handler = action === 'approve' ? this.onApprove : this.onCancel
        if (!handler || (action === 'approve' ? this.approveDisabled : this.cancelDisabled)) {
            return
        }
        this.pendingAction = action
        this.localError = ''
        // 确认可能已产生副作用；即使工具结果提交失败，也不在同一卡片重复执行。
        this.responded = action === 'approve'
        try {
            await handler()
            this.responded = true
        } catch (e) {
            this.localError = e instanceof Error ? e.message : this.$t(action === 'approve' ? '执行失败' : '取消失败')
        } finally {
            this.pendingAction = null
        }
    }

    mounted() {
        if (!this.cardRef) {
            return
        }
        this.unbindAutoCollapse = bindCardAutoCollapse(
            this.cardRef,
            () => this.status === 'complete' && this.expanded && !this.manuallyExpanded,
            () => { this.expanded = false },
        )
    }

    unmounted() {
        this.unbindAutoCollapse?.()
    }
}

export default toNative(ToolCard)

// 解析 JSON 结果，无法解析时返回原文
function parseResult(value: unknown): unknown {
    if (typeof value !== 'string') {
        return value
    }
    try {
        return JSON.parse(value)
    } catch {
        return value
    }
}

// 判断是否为普通对象
function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null && !Array.isArray(value)
}

// 生成列表项的标题与摘要
function formatResourceItem(value: unknown, index: number): ResourceItem {
    if (!isRecord(value)) {
        return { title: `#${index + 1}`, subtitle: formatValue(value) }
    }

    const titleKey = ['name', 'title', 'hostname', 'host', 'id', 'shortId', 'path', 'image'].find(key => value[key] !== undefined)
    const title = titleKey ? formatValue(value[titleKey]) : `#${index + 1}`
    const subtitle = Object.entries(value)
        .filter(([key, item]) => key !== titleKey && item !== null && item !== undefined && typeof item !== 'object')
        .slice(0, 3)
        .map(([key, item]) => `${key}: ${formatValue(item)}`)
        .join(' · ')
    return { title, subtitle }
}

// 将值转为简短文本
function formatValue(value: unknown): string {
    if (value === null || value === undefined || value === '') {
        return '-'
    }
    if (typeof value === 'number' || typeof value === 'boolean') {
        return String(value)
    }
    const text = typeof value === 'string' ? value : JSON.stringify(value)
    return text.length > 180 ? `${text.slice(0, 180)}…` : text
}
</script>

<template>
  <div ref="cardRef" class="copilot-tool-card not-prose min-w-0 py-1" :data-status="status">
    <div class="card w-full bg-white">
      <button
        type="button"
        class="card-header w-full text-left justify-between px-3 py-2"
        :class="{ 'border-b-0': !expanded, 'cursor-pointer hover:bg-slate-50': status === 'complete' }"
        :disabled="status !== 'complete'"
        :aria-expanded="expanded"
        :aria-controls="bodyID"
        @click="toggleExpanded"
      >
        <span class="inline-info min-w-0 flex-1">
          <span class="card-icon" :class="waitingApproval ? 'bg-amber-100 text-amber-600' : 'bg-primary-100 text-primary-600'">
            <i class="fas" :class="waitingApproval ? 'fa-shield-halved' : 'fa-terminal'" aria-hidden="true"></i>
          </span>
          <span class="min-w-0 block">
            <span class="item-title-sm">{{ $t(cardTitle) }}</span>
            <span v-if="target" class="item-subtitle-mono" :class="{ 'whitespace-normal wrap-anywhere text-slate-600': waitingApproval }" :title="target">{{ target }}</span>
          </span>
        </span>
        <span v-if="badge" class="badge-sm flex-shrink-0" :class="badgeClass">{{ badge }}</span>
        <i v-if="status === 'complete'" class="fas flex-shrink-0 text-xs text-slate-400" :class="expanded ? 'fa-chevron-up' : 'fa-chevron-down'" aria-hidden="true"></i>
      </button>

      <div v-show="expanded" :id="bodyID" class="card-body flex flex-col gap-2 px-3 py-2">
        <template v-if="status !== 'inProgress'">
          <p v-if="previewError" class="copilot-tool-line">
            <i class="fas fa-circle-exclamation text-red-600" aria-hidden="true"></i>
            <span>{{ previewError }}</span>
          </p>
          <pre v-if="previewText !== undefined" class="log-output terminal-surface max-h-48 overflow-auto rounded-lg px-2.5 py-1.5">{{ previewText }}</pre>
          <p v-if="notice" class="copilot-tool-line">
            <i class="fas" :class="waitingApproval ? 'fa-triangle-exclamation text-amber-600' : 'fa-shield-halved text-slate-500'" aria-hidden="true"></i>
            <span :class="{ 'text-amber-700': waitingApproval }">{{ $t(notice) }}</span>
          </p>

          <details v-if="parameters.length" class="rounded-lg border border-slate-200 bg-slate-50">
            <summary class="px-3 py-2 text-xs font-medium text-slate-600 cursor-pointer">{{ $t('查看请求参数') }}</summary>
            <div class="border-t border-slate-200 p-3 space-y-3">
              <div v-for="parameter in parameters" :key="parameter.label">
                <p class="text-xs text-slate-500 mb-1">{{ parameter.label }}</p>
                <pre class="log-output max-h-48 overflow-auto text-slate-700">{{ parameter.value }}</pre>
              </div>
            </div>
          </details>
        </template>

        <p v-if="status === 'inProgress'" class="copilot-tool-line">
          <i class="fas fa-circle-notch fa-spin text-primary-500" aria-hidden="true"></i>
          <span>{{ $t('正在生成请求参数…') }}</span>
        </p>

        <template v-else-if="waitingApproval">
          <p v-if="localError" class="copilot-tool-line">
            <i class="fas fa-circle-exclamation text-red-600" aria-hidden="true"></i>
            <span>{{ localError }}</span>
          </p>
          <div class="flex flex-wrap items-center justify-end gap-2">
            <CopilotChatSuggestionPill :disabled="cancelDisabled" :is-loading="pendingAction === 'cancel'" @click="submit('cancel')">
              {{ $t('取消') }}
            </CopilotChatSuggestionPill>
            <CopilotChatSuggestionPill :class="badge === 'DELETE' ? 'text-red-700' : 'text-primary-700'" :disabled="approveDisabled" :is-loading="pendingAction === 'approve'" @click="submit('approve')">
              {{ $t(approveLabel) }}
            </CopilotChatSuggestionPill>
          </div>
        </template>

        <p v-else-if="status === 'executing'" class="copilot-tool-line">
          <i class="fas fa-circle-notch fa-spin text-primary-500" aria-hidden="true"></i>
          <span>{{ $t(waitingText ?? (badge === 'GET' ? '正在读取资源…' : '正在执行操作…')) }}</span>
        </p>

        <template v-else>
          <p v-if="resultCanceled || !resultSuccess || resultMessage" class="copilot-tool-line">
            <i
              class="fas"
              :class="resultCanceled ? 'fa-ban text-slate-500' : resultUntracked ? 'fa-circle-info text-slate-500' : resultSuccess ? 'fa-circle-check text-emerald-600' : 'fa-circle-exclamation text-red-600'"
              aria-hidden="true"
            ></i>
            <span>{{ resultMessage || $t(resultCanceled ? '用户取消了操作' : '请求失败') }}</span>
          </p>

          <pre v-if="output" class="log-output max-h-48 overflow-auto rounded-lg bg-slate-50 text-slate-700">{{ output }}</pre>
          <template v-else-if="resultSuccess && Array.isArray(payload)">
            <div class="flex items-center justify-between text-xs text-slate-400">
              <span>{{ $t('资源列表') }}</span>
              <span>{{ $t('共') }} {{ payload.length }} {{ $t('项') }}</span>
            </div>
            <div v-if="resourceItems.length" class="divide-y divide-slate-100 rounded-lg border border-slate-200 overflow-hidden">
              <div v-for="(item, index) in resourceItems" :key="index" class="px-3 py-2 min-w-0">
                <span class="item-title-sm">{{ $t(item.title) }}</span>
                <span v-if="item.subtitle" class="item-subtitle">{{ item.subtitle }}</span>
              </div>
            </div>
            <p v-if="payload.length > resourceItems.length" class="text-xs text-slate-400">{{ $t('仅展示前') }} {{ resourceItems.length }} {{ $t('项，完整结果仍会提供给 AI 助手。') }}</p>
          </template>

          <dl v-else-if="resultSuccess && resourceRows.length" class="divide-y divide-slate-100 rounded-lg border border-slate-200 overflow-hidden">
            <div v-for="row in resourceRows" :key="row.key" class="flex items-start gap-3 px-3 py-2">
              <dt class="w-24 flex-shrink-0 text-xs text-slate-400 break-all">{{ row.key }}</dt>
              <dd class="min-w-0 text-xs text-slate-600 break-all">{{ row.value }}</dd>
            </div>
          </dl>

          <p v-else-if="resultSuccess && resourceText" class="text-sm text-slate-600 break-words">{{ resourceText }}</p>
          <p v-else-if="resultSuccess && !resultMessage" class="copilot-tool-line">
            <i class="fas fa-circle-check text-emerald-600" aria-hidden="true"></i>
            <span>{{ $t('请求执行成功') }}</span>
          </p>
        </template>
      </div>
    </div>
  </div>
</template>
