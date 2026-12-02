<script lang="ts">
import { Component, toNative, Vue } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { AlertAction, AlertRecord, AlertState } from '@/service/types'

import { formatLocalDateTime } from '@/helper/format'

import PageSearch from '@/component/page-search.vue'

@Component({ components: { PageSearch } })
class Alerts extends Vue {
    portal = usePortal()
    rows: AlertRecord[] = []
    state: AlertState | '' = ''
    searchText = ''
    loading = false
    failed = false
    busy = ''
    expanded = new Set<string>()

    get canAct() {
        return this.portal.hasPerm('POST /api/system/alerts/:id/:action')
    }

    get filteredRows() {
        const keyword = this.searchText.trim().toLowerCase()
        return this.rows.filter(row =>
            (!this.state || row.state === this.state) &&
            (!keyword || [row.event.title, row.event.message, row.event.event, row.key, row.acknowledgedBy]
                .some(value => value.toLowerCase().includes(keyword)))
        )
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

    async loadAlerts() {
        if (this.loading) {
            return
        }
        this.loading = true
        this.failed = false
        try {
            const response = await api.systemAlertList({ limit: 500 })
            this.rows = response.payload || []
        } catch {
            this.failed = true
        } finally {
            this.loading = false
        }
    }

    async act(row: AlertRecord, action: AlertAction) {
        if (this.busy || !this.canAct) {
            return
        }
        this.busy = row.id
        try {
            await api.systemAlertAction(row.id, action)
            await this.loadAlerts()
        } finally {
            this.busy = ''
        }
    }

    mounted() {
        this.loadAlerts()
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
    </div>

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
      <div v-for="row in filteredRows" :key="row.id" class="card-body">
        <div class="flex flex-col gap-3 md:flex-row md:justify-between">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2 mb-1">
              <span class="badge-sm" :class="levelClass(row)">{{ stateLabel(row.state) }}</span>
              <code class="text-xs text-slate-500">{{ row.event.event }}</code>
              <span v-if="row.acknowledgedAt" class="badge-sm bg-emerald-100 text-emerald-700">{{ $t('已确认') }}</span>
              <span v-if="isSilenced(row)" class="badge-sm bg-slate-100 text-slate-600">{{ $t('静默') }}</span>
            </div>
            <h2 class="font-medium break-all">{{ row.event.title }}</h2>
            <p class="text-sm text-slate-500 break-all">{{ row.event.message }}</p>
            <p class="text-xs text-slate-500 mt-2">{{ $t('时间') }}: {{ formatTime(row.updatedAt) }} · {{ $t('次数') }}: {{ row.count }}</p>
          </div>
          <div class="flex flex-wrap items-start gap-2">
            <button class="btn btn-secondary" @click="toggleDetails(row.id)">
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
        <div v-if="expanded.has(row.id)" class="mt-3 pt-3 border-t border-slate-200 space-y-2 text-sm">
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <p>{{ $t('首次发生') }}: {{ formatTime(row.firstSeen) }}</p>
            <p>{{ $t('已确认') }}: {{ row.acknowledgedBy || '—' }} {{ formatTime(row.acknowledgedAt) }}</p>
            <p>{{ $t('静默') }}: {{ formatTime(row.silencedUntil) }}</p>
            <p>{{ $t('通知结果') }}: {{ $t('成功') }} {{ row.delivery.succeeded }} · {{ $t('失败') }} {{ row.delivery.failed }} · {{ $t('等待') }} {{ row.delivery.pending }} · {{ $t('跳过') }} {{ row.delivery.skipped }}</p>
          </div>
          <pre class="text-xs bg-slate-50 rounded p-3 overflow-auto whitespace-pre-wrap break-all">{{ JSON.stringify(row.event.data, null, 2) }}</pre>
        </div>
      </div>
    </div>
  </div>
</template>
