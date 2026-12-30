<script lang="ts">
import { jsonrepair } from 'jsonrepair'
import { Component, toNative, Vue } from 'vue-facing-decorator'

import api from '@/service/api'
import type { AuditLog } from '@/service/types'

import { formatLocalDateTime } from '@/helper/format'

import CodeEditor from '@/component/coder'
import BaseModal from '@/component/modal.vue'
import OptionMultiSelect from '@/component/option-multi-select.vue'
import PageSearch from '@/component/page-search.vue'

const hideAGUIFilter = 'hide-ai-assistant'
const userFilterPrefix = 'user:'

@Component({
    components: { BaseModal, CodeEditor, OptionMultiSelect, PageSearch }
})
class AuditLogs extends Vue {
    // ─── 数据属性 ───
    logs: AuditLog[] = []
    loading = false
    selectedFilters: string[] = []
    searchText = ''

    // ─── 详情 Modal ───
    detailOpen = false
    detailLog: AuditLog | null = null

    // ─── 计算属性 ───
    get detailBody(): string {
        if (!this.detailLog?.body) {
            return ''
        }
        try {
            let parsed = JSON.parse(this.detailLog.body)
            parsed = this.unwrapJson(parsed)
            return JSON.stringify(parsed, null, 2)
        } catch {
            try {
                const repaired = jsonrepair(this.detailLog.body)
                let parsed = JSON.parse(repaired)
                parsed = this.unwrapJson(parsed)
                return JSON.stringify(parsed, null, 2)
            } catch {
                return this.detailLog.body
            }
        }
    }

    get selectedUsernames() {
        return new Set(this.selectedFilters
            .filter(value => value.startsWith(userFilterPrefix))
            .map(value => value.slice(userFilterPrefix.length)))
    }

    get filteredLogs() {
        let list = this.logs
        if (this.selectedFilters.includes(hideAGUIFilter)) {
            list = list.filter(log => !/^\/api\/copilot\/agui(?:\?|$)/.test(log.uri))
        }
        const usernames = this.selectedUsernames
        if (usernames.size > 0) {
            list = list.filter(log => usernames.has(log.username))
        }
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return list
        }
        return list.filter((log: AuditLog) =>
            (log.username || '').toLowerCase().includes(keyword) ||
            (log.method || '').toLowerCase().includes(keyword) ||
            (log.uri || '').toLowerCase().includes(keyword) ||
            (log.body || '').toLowerCase().includes(keyword) ||
            (log.ip || '').toLowerCase().includes(keyword) ||
            String(log.statusCode || '').includes(keyword)
        )
    }

    get filterOptions() {
        const usernames = new Set([...this.selectedUsernames, ...this.logs.map(log => log.username)])
        return [
            { value: hideAGUIFilter, label: this.$t('不看 AI 助手') },
            ...Array.from(usernames).sort().map(username => ({ value: userFilterPrefix + username, label: username }))
        ]
    }

    // ─── 方法 ───
    showDetail(log: AuditLog) {
        this.detailLog = log
        this.detailOpen = true
    }

    async loadLogs() {
        if (this.loading) {
            return
        }
        this.loading = true
        try {
            const res = await api.systemAuditLogList()
            this.logs = res.payload || []
        } finally {
            this.loading = false
        }
    }

    methodClass(method: string): string {
        const map: Record<string, string> = {
            POST: 'bg-emerald-100 text-emerald-700',
            PUT: 'bg-blue-100 text-blue-700',
            PATCH: 'bg-blue-100 text-blue-700',
            DELETE: 'bg-red-100 text-red-700',
        }
        return map[method] || 'bg-slate-100 text-slate-700'
    }

    formatTimestamp(timestamp: string): string {
        return formatLocalDateTime(new Date(timestamp))
    }

    formatDuration(duration: number): string {
        return duration < 1000 ? `${duration}ms` : `${(duration / 1000).toFixed(2)}s`
    }

    unwrapJson(parsed: unknown): unknown {
        if (typeof parsed === 'string') {
            try {
                return JSON.parse(parsed)
            } catch {}
        }
        return parsed
    }

    formatBody(body: string): string {
        try {
            let parsed = JSON.parse(body)
            parsed = this.unwrapJson(parsed)
            return JSON.stringify(parsed)
        } catch {
            return body
        }
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadLogs()
    }
}

export default toNative(AuditLogs)
</script>

<template>
  <div class="page page-viewport">
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop flex-wrap gap-3">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-rose-500">
            <i class="fas fa-clipboard-list text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('操作审计') }}</h1>
            <p class="title-subtitle">{{ $t('查看和检索所有用户的操作记录') }}</p>
          </div>
        </div>
        <div class="action-group max-w-full flex-wrap">
          <PageSearch v-model="searchText" search-key="system-audit-logs" :placeholder="$t('搜索用户、URI 或 IP...')" focus-color="rose" type-to-search />
          <div class="w-36 max-w-full min-w-0">
            <OptionMultiSelect v-model="selectedFilters" :options="filterOptions" placeholder="所有用户" aria-label="用户" tone="rose" toolbar />
          </div>
          <button class="btn btn-secondary" :disabled="loading" :aria-busy="loading" @click="loadLogs()">
            <i :class="loading ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('刷新') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile mb-3">
        <div class="title-group flex-1">
          <div class="page-icon bg-rose-500">
            <i class="fas fa-clipboard-list text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('操作审计') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('查看用户操作记录') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" :disabled="loading" :aria-busy="loading" @click="loadLogs()">
            <i :class="['fas text-sm', loading ? 'fa-spinner fa-spin' : 'fa-rotate']" aria-hidden="true"></i>
          </button>
        </div>
      </div>
      <div class="mobile-search inline-info -mx-4 -mb-3 border-b-0">
        <PageSearch v-model="searchText" class="min-w-0 flex-1" search-key="system-audit-logs" :placeholder="$t('搜索用户、URI 或 IP...')" width-class="w-full" focus-color="rose" />
        <div class="w-28 shrink-0">
          <OptionMultiSelect v-model="selectedFilters" :options="filterOptions" placeholder="所有用户" aria-label="用户" tone="rose" toolbar />
        </div>
      </div>
    </div>

    <!-- Loading -->
    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <!-- 空状态 -->
    <div v-else-if="filteredLogs.length === 0" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-clipboard-list text-4xl text-slate-300"></i>
        </div>
        <p class="empty-state-title">{{ logs.length === 0 ? $t('暂无审计日志') : $t('未找到匹配日志') }}</p>
        <p class="empty-state-description">{{ logs.length === 0 ? $t('用户操作记录将在此展示') : $t('尝试更换关键词或清空搜索条件') }}</p>
      </div>
    </div>

    <!-- 日志列表 -->
    <template v-else>
      <!-- 桌面表格 -->
      <div class="card-table card-table-desktop">
        <table class="data-table">
          <thead>
            <tr class="data-table-heading">
              <th class="th">{{ $t('用户') }}</th>
              <th class="w-20 th">{{ $t('方法') }}</th>
              <th class="th">URI</th>
              <th class="th">Body</th>
              <th class="w-24 th">{{ $t('状态') }}</th>
              <th class="w-20 th">{{ $t('耗时') }}</th>
              <th class="w-36 th">{{ $t('时间') }}</th>
            </tr>
          </thead>
          <tbody class="data-table-body">
            <tr v-for="(log, idx) in filteredLogs" :key="idx" class="data-table-row">
              <!-- 用户 -->
              <td class="td-resource">
                <div class="inline-info">
                  <div class="row-icon bg-rose-400">
                    <i class="fas fa-user text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ log.username }}</span>
                    <span class="item-subtitle-mono">{{ log.ip }}</span>
                  </div>
                </div>
              </td>
              <!-- 方法 -->
              <td class="px-4 py-3">
                <span class="badge-sm font-mono" :class="methodClass(log.method)">{{ log.method }}</span>
              </td>
              <!-- URI -->
              <td class="px-4 py-3 max-w-[240px]">
                <code class="text-xs text-slate-700 font-mono truncate block">{{ log.uri }}</code>
              </td>
              <!-- Body -->
              <td class="px-4 py-3 max-w-[200px]">
                <button v-if="log.body" type="button" class="btn-icon btn-icon-slate max-w-full gap-1.5 text-left" :title="$t('查看详情')" @click="showDetail(log)">
                  <i class="fas fa-circle-info text-xs shrink-0" aria-hidden="true"></i>
                  <code class="text-xs font-mono truncate">{{ formatBody(log.body) }}</code>
                </button>
                <span v-else class="text-xs text-slate-300">-</span>
              </td>
              <!-- 状态 -->
              <td class="px-4 py-3">
                <span v-if="log.success" class="inline-flex items-center gap-1 text-xs font-medium text-emerald-600">
                  <i class="fas fa-circle-check"></i>{{ log.statusCode }}
                </span>
                <span v-else class="inline-flex items-center gap-1 text-xs font-medium text-red-600">
                  <i class="fas fa-circle-xmark"></i>{{ log.statusCode }}
                </span>
              </td>
              <!-- 耗时 -->
              <td class="px-4 py-3 text-xs text-slate-500">{{ formatDuration(log.duration) }}</td>
              <!-- 时间 -->
              <td class="px-4 py-3 text-xs text-slate-600 whitespace-nowrap">{{ formatTimestamp(log.timestamp) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 移动卡片列表 -->
      <div class="card-list-mobile">
        <div v-for="(log, idx) in filteredLogs" :key="idx" class="card-interactive">
          <!-- 顶部：用户 + 时间 -->
          <div class="flex items-center justify-between mb-3">
            <div class="inline-info flex-1">
              <div class="list-icon bg-rose-400">
                <i class="fas fa-user text-white text-base"></i>
              </div>
              <div class="min-w-0">
                <span class="item-title-sm">{{ log.username }}</span>
                <span class="item-subtitle-mono">{{ log.ip }}</span>
              </div>
            </div>
            <span class="text-xs text-slate-400 whitespace-nowrap ml-2 flex-shrink-0">{{ formatTimestamp(log.timestamp) }}</span>
          </div>

          <!-- 方法 + URI -->
          <div class="card-prop-row-start">
            <span class="badge-sm font-mono flex-shrink-0" :class="methodClass(log.method)">{{ log.method }}</span>
            <code class="text-xs text-slate-700 font-mono truncate">{{ log.uri }}</code>
          </div>

          <!-- Body -->
          <div v-if="log.body" class="card-prop-row">
            <span class="prop-label">Body</span>
            <button type="button" class="btn-icon btn-icon-slate min-w-0 gap-1.5 text-left" :title="$t('查看详情')" @click="showDetail(log)">
              <i class="fas fa-circle-info text-xs shrink-0" aria-hidden="true"></i>
              <code class="text-xs font-mono truncate">{{ formatBody(log.body) }}</code>
            </button>
          </div>

          <!-- 状态 + 耗时 -->
          <div class="flex items-center gap-3 pt-2 border-t border-slate-100">
            <span v-if="log.success" class="inline-flex items-center gap-1 text-xs font-medium text-emerald-600">
              <i class="fas fa-circle-check"></i>{{ log.statusCode }}
            </span>
            <span v-else class="inline-flex items-center gap-1 text-xs font-medium text-red-600">
              <i class="fas fa-circle-xmark"></i>{{ log.statusCode }}
            </span>
            <span class="text-xs text-slate-400">{{ formatDuration(log.duration) }}</span>
          </div>
        </div>
      </div>
    </template>

    <BaseModal v-model="detailOpen" :title="$t('详情')" :subtitle="detailLog ? `${detailLog.method} ${detailLog.uri}` : ''" :show-confirm="false">
      <CodeEditor :model-value="detailBody" language="json" height="50vh" :disabled="true" :line-wrapping="false" />
    </BaseModal>
  </div>
</template>
