<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useId } from 'vue'

import { usePortal } from '@/stores'

import { executeCopilotAPI, previewCopilotAPICall } from '@/helper/copilot/api'
import type { CopilotAPIArgs } from '@/helper/copilot/api'
import { bindCardAutoCollapse } from '@/helper/copilot/card-scroll'
import { sanitizeCopilotValue as sanitizeValue } from '@/helper/copilot/sanitize'

const portal = usePortal()
const t = portal.t
// 节点视角下，调用实际作用于该节点，卡片上标出避免误操作
const nodeName = computed(() => portal.currentNodeId
    ? portal.nodes.find(n => n.id === portal.currentNodeId)?.name || portal.currentNodeId
    : '')

type ToolStatus = 'inProgress' | 'executing' | 'complete'

interface ResourceItem {
    title: string
    subtitle: string
}

interface ResourceRow {
    key: string
    value: string
}

const props = withDefaults(defineProps<{
    args?: Partial<CopilotAPIArgs>
    status?: ToolStatus
    result?: unknown
    respond?: (result: unknown) => Promise<void>
    approval?: boolean
}>(), {
    args: () => ({}),
    status: 'inProgress',
    result: undefined,
    respond: undefined,
    approval: false,
})

const pendingAction = ref<'approve' | 'cancel' | null>(null)
const responded = ref(false)
const localError = ref('')
const cardRef = ref<HTMLElement>()
const expanded = ref(true)
const manuallyExpanded = ref(false)
const bodyID = useId()
let unbindAutoCollapse: (() => void) | undefined

onMounted(() => {
    if (!cardRef.value) {
        return
    }
    unbindAutoCollapse = bindCardAutoCollapse(
        cardRef.value,
        () => props.status === 'complete' && expanded.value && !manuallyExpanded.value,
        () => { expanded.value = false },
    )
})
onUnmounted(() => unbindAutoCollapse?.())

function toggleExpanded() {
    expanded.value = !expanded.value
    manuallyExpanded.value = expanded.value
}

const preview = computed(() => previewCopilotAPICall(props.args))
const method = computed(() => preview.value.method)
const path = computed(() => preview.value.path.replace(/^\/+/, ''))
const previewError = computed(() => preview.value.error || '')
const isDanger = computed(() => method.value === 'DELETE')
const methodClass = computed(() => {
    if (method.value === 'GET') {
        return 'bg-blue-50 text-blue-700'
    }
    if (isDanger.value) {
        return 'bg-red-50 text-red-700'
    }
    return 'bg-amber-50 text-amber-700'
})
const cardTitle = computed(() => {
    if (props.approval && props.status === 'executing') {
        return t('等待确认')
    }
    if (props.status === 'inProgress') {
        return t('正在准备操作')
    }
    if (props.status === 'executing') {
        return method.value === 'GET' ? t('正在查询资源') : t('正在执行变更')
    }
    if (resultCanceled.value) {
        return t('操作已取消')
    }
    return resultSuccess.value ? t('操作完成') : t('操作失败')
})

const parsedResult = computed(() => parseResult(props.result))
const resultRecord = computed(() => isRecord(parsedResult.value) ? parsedResult.value : null)
const resultSuccess = computed(() => resultRecord.value?.success !== false)
const resultCanceled = computed(() => resultRecord.value?.canceled === true)
const resultMessage = computed(() => {
    const message = resultRecord.value?.message
    return typeof message === 'string' ? message : ''
})
const payload = computed(() => {
    const result = resultRecord.value
    if (!result) {
        return sanitizeValue(parsedResult.value)
    }
    if ('payload' in result) {
        return sanitizeValue(result.payload)
    }

    const rest = Object.fromEntries(
        Object.entries(result).filter(([key]) => !['success', 'message', 'canceled'].includes(key)),
    )
    return Object.keys(rest).length ? sanitizeValue(rest) : null
})
const resourceItems = computed<ResourceItem[]>(() => {
    if (!Array.isArray(payload.value)) {
        return []
    }
    return payload.value.slice(0, 6).map((item, index) => formatResourceItem(item, index))
})
const resourceRows = computed<ResourceRow[]>(() => {
    if (!isRecord(payload.value)) {
        return []
    }
    return Object.entries(payload.value).slice(0, 10).map(([key, value]) => ({
        key,
        value: formatValue(value),
    }))
})
const resourceText = computed(() => {
    if (payload.value === null || payload.value === undefined || Array.isArray(payload.value) || isRecord(payload.value)) {
        return ''
    }
    return formatValue(payload.value)
})
const bodyPreview = computed(() => formatJSONPreview(preview.value.body))
const paramsPreview = computed(() => formatJSONPreview(preview.value.query))

async function approve() {
    if (!props.respond || pendingAction.value || responded.value || previewError.value) {
        return
    }
    pendingAction.value = 'approve'
    localError.value = ''
    try {
        const result = await executeCopilotAPI(normalizeArgs(props.args), 'mutation')
        responded.value = true
        await props.respond(result)
    } catch (e) {
        localError.value = e instanceof Error ? e.message : t('执行失败')
    } finally {
        pendingAction.value = null
    }
}

async function cancel() {
    if (!props.respond || pendingAction.value || responded.value) {
        return
    }
    pendingAction.value = 'cancel'
    localError.value = ''
    try {
        await props.respond({ success: false, canceled: true, message: t('用户取消了操作') })
        responded.value = true
    } catch (e) {
        localError.value = e instanceof Error ? e.message : t('取消失败')
    } finally {
        pendingAction.value = null
    }
}

function normalizeArgs(args: Partial<CopilotAPIArgs>): CopilotAPIArgs {
    return {
        callRef: String(args.callRef || ''),
        arguments: args.arguments ? String(args.arguments) : undefined,
    }
}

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

function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function formatJSONPreview(value: unknown): string {
    if (value === undefined || value === null) {
        return ''
    }
    return JSON.stringify(sanitizeValue(value), null, 2)
}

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

function formatValue(value: unknown): string {
    if (value === null || value === undefined || value === '') {
        return '-'
    }
    if (typeof value === 'string') {
        return value.length > 180 ? `${value.slice(0, 180)}…` : value
    }
    if (typeof value === 'number' || typeof value === 'boolean') {
        return String(value)
    }
    const text = JSON.stringify(value)
    return text.length > 180 ? `${text.slice(0, 180)}…` : text
}
</script>

<template>
  <!-- 工具 UI 不继承 Markdown 正文的段落/列表间距及 code 引号。 -->
  <div ref="cardRef" class="min-w-0 py-1.5">
    <div class="card w-full bg-white">
      <button
        type="button"
        class="card-header w-full text-left justify-between px-3 py-2.5"
        :class="{ 'border-b-0': !expanded, 'cursor-pointer hover:bg-slate-50': status === 'complete' }"
        :disabled="status !== 'complete'"
        :aria-expanded="expanded"
        :aria-controls="bodyID"
        @click="toggleExpanded"
      >
        <span class="inline-info min-w-0 flex-1">
          <span class="card-icon" :class="approval && status === 'executing' ? 'bg-amber-100 text-amber-600' : 'bg-primary-100 text-primary-600'">
            <i class="fas" :class="approval && status === 'executing' ? 'fa-shield-halved' : 'fa-terminal'"></i>
          </span>
          <span class="min-w-0 block">
            <span class="item-title-sm">{{ cardTitle }}</span>
            <code class="item-subtitle-mono">{{ nodeName ? `[${nodeName}] ` : '' }}{{ path || props.args.callRef || $t('等待调用引用') }}</code>
          </span>
        </span>
        <span v-if="method" class="badge-sm flex-shrink-0" :class="methodClass">{{ method }}</span>
        <i v-if="status === 'complete'" class="fas flex-shrink-0 text-xs text-slate-400" :class="expanded ? 'fa-chevron-up' : 'fa-chevron-down'" aria-hidden="true"></i>
      </button>

      <div v-show="expanded" :id="bodyID" class="card-body p-3 space-y-3">
        <div v-if="status === 'inProgress'" class="flex items-center gap-2 text-sm text-slate-500">
          <span class="spinner w-4 h-4"></span>
          <span>{{ $t('正在生成请求参数…') }}</span>
        </div>

        <template v-else-if="approval && status === 'executing'">
          <div v-if="previewError" class="rounded-lg bg-red-50 border border-red-200 p-3">
            <p class="text-sm font-medium text-red-600">{{ previewError }}</p>
          </div>
          <div class="rounded-lg bg-amber-50 border border-amber-200 p-3">
            <p class="text-sm font-medium text-amber-700">{{ $t('此请求会修改服务器状态，请确认后执行。') }}</p>
          </div>

          <details v-if="paramsPreview || bodyPreview" class="rounded-lg border border-slate-200 bg-slate-50">
            <summary class="px-3 py-2 text-xs font-medium text-slate-600 cursor-pointer">{{ $t('查看请求参数') }}</summary>
            <div class="border-t border-slate-200 p-3 space-y-3">
              <div v-if="paramsPreview">
                <p class="text-xs text-slate-400 mb-1">Query</p>
                <pre class="text-xs text-slate-600 whitespace-pre-wrap break-all">{{ paramsPreview }}</pre>
              </div>
              <div v-if="bodyPreview">
                <p class="text-xs text-slate-400 mb-1">Body</p>
                <pre class="text-xs text-slate-600 whitespace-pre-wrap break-all">{{ bodyPreview }}</pre>
              </div>
            </div>
          </details>

          <p v-if="localError" class="text-xs text-red-600">{{ localError }}</p>
          <div class="flex items-center justify-end gap-2 pt-1">
            <button type="button" class="btn btn-secondary" :disabled="!!pendingAction || responded" :aria-busy="pendingAction === 'cancel'" @click="cancel">
              <span v-if="pendingAction === 'cancel'" class="spinner w-3.5 h-3.5" aria-hidden="true"></span>
              {{ $t('取消') }}
            </button>
            <button type="button" class="btn" :class="isDanger ? 'btn-danger' : 'btn-primary'" :disabled="!!pendingAction || responded || !!previewError" :aria-busy="pendingAction === 'approve'" @click="approve">
              <span v-if="pendingAction === 'approve'" class="spinner w-3.5 h-3.5" aria-hidden="true"></span>
              {{ $t('确认执行') }}
            </button>
          </div>
        </template>

        <div v-else-if="status === 'executing'" class="flex items-center gap-2 text-sm text-slate-500">
          <span class="spinner w-4 h-4"></span>
          <span>{{ method === 'GET' ? $t('正在读取资源…') : $t('正在执行操作…') }}</span>
        </div>

        <template v-else>
          <div v-if="resultCanceled" class="rounded-lg bg-slate-50 px-3 py-2 text-sm text-slate-500">
            {{ resultMessage || $t('用户取消了操作') }}
          </div>
          <div v-else-if="!resultSuccess" class="rounded-lg bg-red-50 border border-red-200 px-3 py-2 text-sm text-red-600">
            {{ resultMessage || $t('请求失败') }}
          </div>
          <p v-else-if="resultMessage" class="text-sm text-emerald-600 font-medium">{{ resultMessage }}</p>

          <template v-if="resultSuccess && Array.isArray(payload)">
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
          <p v-else-if="resultSuccess && !resultMessage" class="text-sm text-emerald-600 font-medium">{{ $t('请求执行成功') }}</p>
        </template>
      </div>
    </div>
  </div>
</template>
