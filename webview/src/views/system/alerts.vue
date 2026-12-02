<script lang="ts">
import { Component, toNative, Vue } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { AlertAction, AlertRecord, AlertState } from '@/service/types'

import { formatLocalDateTime } from '@/helper/format'
import { nodePath } from '@/helper/node'

import PageSearch from '@/component/page-search.vue'

interface NodeAlert extends AlertRecord {
    nodeId: string
    nodeName: string
}

interface AlertSource {
    id: string
    name: string
}

@Component({ components: { PageSearch } })
class Alerts extends Vue {
    portal = usePortal()
    rows: NodeAlert[] = []
    sources: AlertSource[] = []
    sourceFilter = 'all'
    unavailable: string[] = []
    private request: AbortController | null = null
    state: AlertState | '' = ''
    searchText = ''
    visibleCount = 100
    loading = false
    failed = false
    busy = ''
    expanded = new Set<string>()

    get aggregate() {
        return !this.portal.currentNodeId && this.portal.hasPerm('GET /api/node/nodes')
    }

    get canAct() {
        return this.portal.hasPerm('POST /api/system/alerts/:id/:action')
    }

    get filteredRows() {
        const keyword = this.searchText.trim().toLowerCase()
        return this.rows.filter(row =>
            (!this.state || row.state === this.state) &&
            (this.sourceFilter === 'all' || row.nodeId === this.sourceFilter) &&
            (!keyword || [row.event.title, row.event.message, row.event.event, row.key, row.acknowledgedBy, row.nodeName]
                .some(value => value.toLowerCase().includes(keyword)))
        )
    }

    get visibleRows() {
        return this.filteredRows.slice(0, this.visibleCount)
    }

    get openCount() {
        return this.rows.filter(row => row.state === 'open').length
    }

    get unacknowledgedCount() {
        return this.rows.filter(row => (row.state === 'open' || row.state === 'event') && !row.acknowledgedAt).length
    }

    stateLabel(state: AlertState) {
        return ({ open: this.$t('未恢复'), recovered: this.$t('已恢复'), closed: this.$t('人工关闭'), event: this.$t('事件') })[state]
    }

    levelClass(row: AlertRecord) {
        if (row.state === 'recovered') {
            return 'bg-emerald-100 text-emerald-700'
        }
        if (row.state === 'closed' || row.event.level === 'info') {
            return 'bg-slate-100 text-slate-600'
        }
        return row.event.level === 'critical' ? 'bg-red-100 text-red-700' : 'bg-amber-100 text-amber-700'
    }

    formatTime(value: number) {
        return value ? formatLocalDateTime(new Date(value * 1000)) : '—'
    }

    isSilenced(row: AlertRecord) {
        return row.silencedUntil > Date.now() / 1000
    }

    toggleDetails(id: string) {
        if (this.expanded.has(id)) {
            this.expanded.delete(id)
        } else {
            this.expanded.add(id)
        }
    }

    rowKey(row: NodeAlert) {
        return row.nodeId + ':' + row.id
    }

    resourceUrl(row: NodeAlert) {
        const kind = row.event.event.split('.')[0]
        const data = row.event.data
        let path = ''
        if (kind === 'resource' && this.portal.hasPerm('GET /api/monitor/host')) {
            path = '/local/monitor'
        } else if (kind === 'container' && this.portal.hasPerm('GET /api/docker/container/:id') && typeof data.containerId === 'string') {
            path = '/docker/container/' + encodeURIComponent(data.containerId)
        } else if (kind === 'certificate' && data.provider === 'apisix' && this.portal.hasPerm('GET /api/apisix/ssls')) {
            path = '/apisix/ssls'
        } else if (kind === 'certificate' && data.provider === 'caddy' && this.portal.hasPerm('GET /api/caddy/certs')) {
            path = '/caddy/certs'
        } else if (kind === 'cron' && this.portal.hasPerm('GET /api/cron/jobs')) {
            path = '/cron/jobs'
        } else if (kind === 'node' && this.portal.hasPerm('GET /api/node/nodes')) {
            path = '/node/access'
        }
        return path ? nodePath(row.nodeId) + '#' + path : ''
    }

    async loadAlerts() {
        if (this.loading) {
            return
        }
        this.loading = true
        this.failed = false
        const request = new AbortController()
        this.request = request
        const localId = this.portal.currentNodeId
        const localName = this.portal.nodes.find(node => node.id === localId)?.name ||
            this.$t(this.aggregate ? '中控' : localId ? '节点' : '本机')
        const sources: AlertSource[] = [{ id: localId, name: localName }]
        const unavailable: string[] = []
        try {
            const response = await api.systemAlertList({ limit: 1000 }, { signal: request.signal, timeout: 10000 })
            const rows: NodeAlert[] = (response.payload || []).map(row => ({ ...row, nodeId: localId, nodeName: localName }))
            if (this.aggregate && !request.signal.aborted) {
                await this.portal.nodeLoad(true)
                if (this.portal.nodesLoadFailed) {
                    unavailable.push(this.$t('节点列表加载失败'))
                } else {
                    const nodes = this.portal.nodes.filter(node => node.status === 'active')
                    sources.push(...nodes.map(node => ({ id: node.id, name: node.name })))
                    unavailable.push(...nodes.filter(node => !node.online).map(node => node.name))
                    const online = nodes.filter(node => node.online)
                    const concurrency = 4
                    for (let i = 0; i < online.length && !request.signal.aborted; i += concurrency) {
                        await Promise.all(online.slice(i, i + concurrency).map(async node => {
                            try {
                                const result = await api.systemAlertList({ limit: 1000 }, {
                                    baseURL: nodePath(node.id) + 'api/',
                                    signal: request.signal,
                                    timeout: 5000,
                                    inlineErrors: true
                                })
                                rows.push(...(result.payload || []).map(row => ({ ...row, nodeId: node.id, nodeName: node.name })))
                            } catch {
                                if (!request.signal.aborted) {
                                    unavailable.push(node.name)
                                }
                            }
                        }))
                    }
                }
            }
            if (!request.signal.aborted) {
                this.rows = rows.sort((a, b) => b.updatedAt - a.updatedAt)
                this.visibleCount = 100
                this.sources = sources
                this.unavailable = unavailable
                if (this.sourceFilter !== 'all' && !sources.some(source => source.id === this.sourceFilter)) {
                    this.sourceFilter = 'all'
                }
            }
        } catch {
            if (!request.signal.aborted) {
                this.rows = []
                this.failed = true
            }
        } finally {
            this.request = null
            this.loading = false
        }
    }

    async act(row: NodeAlert, action: AlertAction) {
        if (this.busy || !this.canAct) {
            return
        }
        this.busy = this.rowKey(row)
        const remote = row.nodeId !== this.portal.currentNodeId
        try {
            await api.systemAlertAction(row.id, action, remote ? {
                baseURL: nodePath(row.nodeId) + 'api/',
                timeout: 10000,
                inlineErrors: true
            } : undefined)
            await this.loadAlerts()
        } catch (error) {
            if (remote) {
                this.portal.showNotification('error', this.$t('请求失败'))
            } else {
                throw error
            }
        } finally {
            this.busy = ''
        }
    }

    mounted() {
        this.loadAlerts()
    }

    unmounted() {
        this.request?.abort()
    }
}

export default toNative(Alerts)
</script>

<template>
  <div class="page">
    <div class="page-toolbar">
      <div class="flex items-center justify-between gap-3">
        <div class="title-group-static">
          <div class="page-icon bg-amber-500">
            <i class="fas fa-bell text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('事件中心') }}</h1>
            <p class="text-xs text-slate-500">{{ $t('告警记录') }}</p>
          </div>
        </div>
        <button class="btn btn-secondary" :disabled="loading || !!busy" @click="loadAlerts()">
          <i class="fas fa-rotate"></i>{{ $t('刷新') }}
        </button>
      </div>
    </div>

    <div class="grid grid-cols-3 gap-3 mb-4">
      <div class="card-body">
        <p class="text-xs text-slate-500">{{ $t('告警记录') }}</p>
        <p class="text-xl font-semibold tabular-nums">{{ rows.length }}</p>
      </div>
      <div class="card-body">
        <p class="text-xs text-slate-500">{{ $t('未恢复') }}</p>
        <p class="text-xl font-semibold tabular-nums text-amber-600">{{ openCount }}</p>
      </div>
      <div class="card-body">
        <p class="text-xs text-slate-500">{{ $t('未确认') }}</p>
        <p class="text-xl font-semibold tabular-nums">{{ unacknowledgedCount }}</p>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-2 mb-4">
      <PageSearch v-model="searchText" search-key="system-alerts" :placeholder="$t('搜索')" focus-color="amber" />
      <select v-model="state" class="select-sm">
        <option value="">{{ $t('全部') }}</option>
        <option value="open">{{ $t('未恢复') }}</option>
        <option value="recovered">{{ $t('已恢复') }}</option>
        <option value="closed">{{ $t('人工关闭') }}</option>
        <option value="event">{{ $t('事件') }}</option>
      </select>
      <select v-if="aggregate" v-model="sourceFilter" class="select-sm" :aria-label="$t('节点')">
        <option value="all">{{ $t('全部节点') }}</option>
        <option v-for="source in sources" :key="source.id" :value="source.id">{{ source.name }}</option>
      </select>
    </div>
    <p v-if="unavailable.length" class="text-sm text-amber-600 mb-3">
      {{ $t('未能读取节点事件') }}: {{ unavailable.join(', ') }}
    </p>

    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>
    <div v-else-if="failed" class="card-body">
      <div class="empty-state">
        <p class="text-slate-600">{{ $t('请求失败') }}</p>
        <button class="btn btn-secondary" @click="loadAlerts()">{{ $t('刷新') }}</button>
      </div>
    </div>
    <div v-else-if="filteredRows.length === 0" class="card-body">
      <div class="empty-state">
        <i class="fas fa-bell text-3xl text-slate-300"></i>
        <p class="text-slate-600 font-medium">{{ $t('暂无告警记录') }}</p>
        <p class="text-xs text-slate-500">{{ $t('尝试更换关键词或清空搜索条件') }}</p>
      </div>
    </div>
    <div v-else class="space-y-3">
      <div v-for="row in visibleRows" :key="rowKey(row)" class="card-body">
        <div class="flex flex-col gap-3 md:flex-row md:justify-between">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2 mb-1">
              <span class="badge-sm" :class="levelClass(row)">{{ stateLabel(row.state) }}</span>
              <code class="text-xs text-slate-500">{{ row.event.event }}</code>
              <span v-if="aggregate" class="badge-sm bg-slate-100 text-slate-600">{{ row.nodeName }}</span>
              <span v-if="row.acknowledgedAt" class="badge-sm bg-emerald-100 text-emerald-700">{{ $t('已确认') }}</span>
              <span v-if="isSilenced(row)" class="badge-sm bg-slate-100 text-slate-600">{{ $t('静默') }}</span>
            </div>
            <h2 class="font-medium break-all">{{ row.event.title }}</h2>
            <p class="text-sm text-slate-500 break-all">{{ row.event.message }}</p>
            <p class="text-xs text-slate-500 mt-2">{{ $t('时间') }}: {{ formatTime(row.updatedAt) }} · {{ $t('次数') }}: {{ row.count }}</p>
          </div>
          <div class="flex flex-wrap items-start gap-2">
            <a v-if="resourceUrl(row)" :href="resourceUrl(row)" class="btn btn-secondary">{{ $t('查看资源') }}</a>
            <button class="btn btn-secondary" @click="toggleDetails(rowKey(row))">
              {{ $t('详情') }}
            </button>
            <template v-if="canAct">
              <button v-if="!row.acknowledgedAt" class="btn btn-secondary" :disabled="!!busy" @click="act(row, 'ack')">{{ $t('确认') }}</button>
              <template v-if="row.state === 'open'">
                <button v-if="isSilenced(row)" class="btn btn-secondary" :disabled="!!busy" @click="act(row, 'unsilence')">{{ $t('解除静默') }}</button>
                <button v-else class="btn btn-secondary" :disabled="!!busy" @click="act(row, 'silence')">{{ $t('静默一小时') }}</button>
                <button class="btn btn-secondary" :disabled="!!busy" @click="act(row, 'close')">{{ $t('人工关闭') }}</button>
              </template>
            </template>
          </div>
        </div>
        <div v-if="expanded.has(rowKey(row))" class="mt-3 pt-3 border-t border-slate-200 space-y-2 text-sm">
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <p>{{ $t('首次发生') }}: {{ formatTime(row.firstSeen) }}</p>
            <p>{{ $t('已确认') }}: {{ row.acknowledgedBy || '—' }} {{ formatTime(row.acknowledgedAt) }}</p>
            <p>{{ $t('静默') }}: {{ formatTime(row.silencedUntil) }}</p>
            <p>{{ $t('通知结果') }}: {{ $t('成功') }} {{ row.delivery.succeeded }} · {{ $t('失败') }} {{ row.delivery.failed }} · {{ $t('等待') }} {{ row.delivery.pending }} · {{ $t('跳过') }} {{ row.delivery.skipped }}</p>
          </div>
          <pre class="text-xs bg-slate-50 rounded p-3 overflow-auto whitespace-pre-wrap break-all">{{ JSON.stringify(row.event.data, null, 2) }}</pre>
          <template v-if="row.initialEvent && row.initialEvent.id !== row.event.id">
            <p class="font-medium">{{ $t('首次告警') }}</p>
            <p class="break-all">{{ row.initialEvent.title }} · {{ row.initialEvent.message }}</p>
            <pre class="text-xs bg-slate-50 rounded p-3 overflow-auto whitespace-pre-wrap break-all">{{ JSON.stringify(row.initialEvent.data, null, 2) }}</pre>
          </template>
        </div>
      </div>
      <div v-if="visibleRows.length < filteredRows.length" class="flex justify-center">
        <button class="btn btn-secondary" @click="visibleCount += 100">{{ $t('加载更多') }}</button>
      </div>
    </div>
  </div>
</template>
