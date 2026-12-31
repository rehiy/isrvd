<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { SystemProcessInfo } from '@/service/types'

import { formatFileSize, POLL_INTERVAL } from '@/helper/format'

import PageSearch from '@/component/page-search.vue'
import PageState from '@/component/page-state.vue'

type ProcessSortKey = 'memoryRss' | 'cpuPercent' | 'ioBPS' | 'gpuMemoryBytes' | 'createTime' | 'pid' | 'name'

interface ProcessTreeRow {
    process: SystemProcessInfo
    depth: number
}

@Component({
    components: { PageSearch, PageState }
})
class SystemProcessInfoView extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    processes: SystemProcessInfo[] = []
    loading = false
    searchText = ''
    sortKey: ProcessSortKey = 'cpuPercent'
    sortDescending = true
    showParentTree = false
    // 是否展示 GPU 列；一旦检测到占用 GPU 的进程便保持展示，
    // 避免采集抖动（采样失败或进程瞬时释放设备）导致表格列反复显隐
    showGPUColumn = false
    private readonly desktopQuery = window.matchMedia?.('(min-width: 768px)')
    desktop = this.desktopQuery?.matches ?? true
    private pollTimer: ReturnType<typeof setInterval> | null = null

    // ─── 计算属性 ───
    // 返回匹配搜索词的进程行，树形模式下保留其祖先进程。
    get filteredProcesses(): ProcessTreeRow[] {
        const keyword = this.searchText.trim().toLowerCase()
        const processByPID = new Map(this.processes.map(process => [process.pid, process]))
        const visiblePIDs = new Set<number>()

        for (const process of this.processes) {
            if (!keyword || this.matchesProcess(process, keyword)) {
                visiblePIDs.add(process.pid)
                if (this.showParentTree) {
                    let parent = processByPID.get(process.ppid)
                    while (parent && !visiblePIDs.has(parent.pid)) {
                        visiblePIDs.add(parent.pid)
                        parent = processByPID.get(parent.ppid)
                    }
                }
            }
        }

        const visibleProcesses = this.processes.filter(process => visiblePIDs.has(process.pid))
        if (!this.showParentTree) {
            return this.sortProcesses(visibleProcesses).map(process => ({ process, depth: 0 }))
        }
        return this.flattenProcessTree(visibleProcesses)
    }

    // 是否可查看进程
    get canList() {
        return this.portal.hasPerm('GET /api/local/processes')
    }

    // 是否可终止进程
    get canKill() {
        return this.portal.hasPerm('POST /api/local/process/:pid/kill')
    }

    // 按界面语言格式化启动时间
    get startTimeFormatter() {
        return new Intl.DateTimeFormat(this.portal.localeMeta.tag, {
            year: 'numeric', month: 'numeric', day: 'numeric',
            hour: 'numeric', minute: 'numeric', second: 'numeric', hour12: false,
        })
    }

    // ─── 展示辅助 ───
    // 格式化内存
    formatMemory(bytes: number) {
        return bytes ? formatFileSize(bytes) : '-'
    }

    // 格式化读写速率
    formatIORate(bytes?: number) {
        return bytes === undefined ? '-' : `${formatFileSize(bytes)}/s`
    }

    // 读写速率之和，用于排序
    ioBPS(process: SystemProcessInfo) {
        return (process.ioReadBps || 0) + (process.ioWriteBps || 0)
    }

    // 格式化百分比
    formatPercent(value?: number) {
        return value === undefined ? '-' : `${value.toFixed(1)}%`
    }

    // 仅持有设备句柄（显存与利用率均为 0，如桌面合成器）不算占用 GPU
    usesGPU(process: SystemProcessInfo) {
        return (process.gpuMemoryBytes || 0) > 0 || (process.gpuUtilization || 0) > 0
    }

    // 格式化显存占用
    formatGPUMemory(process: SystemProcessInfo) {
        return process.gpuMemoryBytes ? formatFileSize(process.gpuMemoryBytes) : '-'
    }

    // 显存之外的 GPU 信息：利用率与设备标识，设备较多时由容器截断展示
    formatGPUDetail(process: SystemProcessInfo) {
        const utilization = this.formatPercent(process.gpuUtilization)
        const devices = process.gpuDevices?.length ? process.gpuDevices.join(', ') : ''
        return devices ? `${utilization} · ${devices}` : utilization
    }

    // 格式化累计 CPU 时间
    formatCPUTime(milliseconds: number) {
        const seconds = Math.floor(milliseconds / 1000)
        if (seconds < 60) {
            return `${seconds}s`
        }
        const minutes = Math.floor(seconds / 60)
        if (minutes < 60) {
            return `${minutes}m ${seconds % 60}s`
        }
        return `${Math.floor(minutes / 60)}h ${minutes % 60}m`
    }

    // 格式化启动时间
    formatStartTime(ts: number) {
        if (!ts) {
            return '-'
        }
        return this.startTimeFormatter.format(ts)
    }

    // 进程树缩进，限制最大层级
    processIndent(depth: number) {
        return `${Math.min(depth, 4) * 16}px`
    }

    // ─── 进程树与排序 ───
    // 判断进程是否匹配搜索词
    matchesProcess(process: SystemProcessInfo, keyword: string) {
        return process.name.toLowerCase().includes(keyword) ||
            String(process.pid).includes(keyword) ||
            String(process.ppid).includes(keyword) ||
            process.username.toLowerCase().includes(keyword) ||
            (process.cmdline || '').toLowerCase().includes(keyword)
    }

    // 将进程树展开为带层级的行，兼容父子关系成环的数据。
    flattenProcessTree(processes: SystemProcessInfo[]): ProcessTreeRow[] {
        const processByPID = new Map(processes.map(process => [process.pid, process]))
        const childrenByPPID = new Map<number, SystemProcessInfo[]>()
        const roots: SystemProcessInfo[] = []

        for (const process of processes) {
            if (process.ppid !== process.pid && processByPID.has(process.ppid)) {
                const children = childrenByPPID.get(process.ppid) || []
                children.push(process)
                childrenByPPID.set(process.ppid, children)
            } else {
                roots.push(process)
            }
        }

        const rows: ProcessTreeRow[] = []
        const visited = new Set<number>()
        const appendBranch = (process: SystemProcessInfo, depth: number) => {
            if (visited.has(process.pid)) {
                return
            }
            visited.add(process.pid)
            rows.push({ process, depth })
            for (const child of this.sortProcesses(childrenByPPID.get(process.pid) || [])) {
                appendBranch(child, depth + 1)
            }
        }

        for (const process of this.sortProcesses(roots)) {
            appendBranch(process, 0)
        }
        for (const process of this.sortProcesses(processes)) {
            appendBranch(process, 0)
        }
        return rows
    }

    // 按当前列和方向排序进程。
    sortProcesses(processes: SystemProcessInfo[]) {
        const direction = this.sortDescending ? -1 : 1
        return [...processes].sort((a, b) => {
            let comparison: number
            if (this.sortKey === 'name') {
                comparison = a.name.localeCompare(b.name, 'zh-CN')
            } else if (this.sortKey === 'ioBPS') {
                comparison = this.ioBPS(a) - this.ioBPS(b)
            } else {
                comparison = (a[this.sortKey] || 0) - (b[this.sortKey] || 0)
            }
            if (comparison !== 0) {
                return comparison * direction
            }
            if (this.sortKey === 'cpuPercent' && a.memoryRss !== b.memoryRss) {
                return (a.memoryRss - b.memoryRss) * direction
            }
            return a.pid - b.pid
        })
    }

    // 切换排序方向
    toggleSortDirection() {
        this.sortDescending = !this.sortDescending
    }

    // ─── 数据加载 ───
    // 加载进程列表，发现使用 GPU 的进程后显示 GPU 列。
    async loadProcesses() {
        if (!this.canList || this.loading) {
            return
        }

        this.loading = true
        try {
            const res = await api.localProcessList()
            this.processes = res.payload?.processes || []
            if (!this.showGPUColumn) {
                this.showGPUColumn = this.processes.some(process => this.usesGPU(process))
            }
        } finally {
            this.loading = false
        }
    }

    // 停止轮询
    stopPoll() {
        if (!this.pollTimer) {
            return
        }
        clearInterval(this.pollTimer)
        this.pollTimer = null
    }

    // 跟随屏幕宽度切换布局
    updateLayout(event: MediaQueryListEvent) {
        this.desktop = event.matches
    }

    // 页面隐藏时停止轮询，恢复显示后刷新
    handleVisibilityChange() {
        if (document.hidden) {
            this.stopPoll()
            return
        }
        this.loadProcesses()
        this.pollTimer ??= setInterval(() => this.loadProcesses(), POLL_INTERVAL)
    }

    // ─── 操作 ───
    // 确认后终止进程，force 表示强制终止。
    openKill(proc: SystemProcessInfo, force = false) {
        if (!this.canKill) {
            return
        }

        const tip = force
            ? this.$t('强制终止不会给进程清理资源的机会，可能导致数据丢失。')
            : this.$t('进程会收到终止信号，允许其自行清理后退出。')
        const question = force
            ? '确定要强制终止 <strong class="text-slate-900">{0}</strong>（PID {1}）吗？{2}'
            : '确定要终止 <strong class="text-slate-900">{0}</strong>（PID {1}）吗？{2}'
        this.portal.showConfirm({
            title: force ? this.$t('强制终止进程') : this.$t('终止进程'),
            message: this.$t(question, proc.name, proc.pid, tip),
            icon: force ? 'fa-skull-crossbones' : 'fa-stop',
            iconColor: force ? 'red' : 'amber',
            confirmText: this.$t('确认{0}', force ? this.$t('强制终止') : this.$t('终止')),
            danger: force,
            showIrreversibleWarning: true,
            onConfirm: async () => {
                await api.localProcessKill(proc.pid, force)
                this.portal.showNotification('success', this.$t('已发送终止信号'))
                await this.loadProcesses()
            }
        })
    }

    // ─── 生命周期 ───
    mounted() {
        if (!this.canList) {
            this.$router.replace('/overview')
            return
        }

        this.desktopQuery?.addEventListener('change', this.updateLayout)
        document.addEventListener('visibilitychange', this.handleVisibilityChange)
        this.handleVisibilityChange()
    }

    unmounted() {
        this.desktopQuery?.removeEventListener('change', this.updateLayout)
        document.removeEventListener('visibilitychange', this.handleVisibilityChange)
        this.stopPoll()
    }
}

export default toNative(SystemProcessInfoView)
</script>

<template>
  <div class="page page-viewport">
    <div class="page-toolbar">
      <div class="toolbar-desktop flex-wrap gap-3">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-primary-500">
            <i class="fas fa-microchip text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('进程管理') }}</h1>
            <p class="title-subtitle">{{ $t('查看本机进程与资源占用，并可按需终止') }}</p>
          </div>
        </div>
        <div class="action-group max-w-full flex-wrap">
          <PageSearch v-model="searchText" search-key="local-process" :placeholder="$t('搜索进程名、PID 或用户...')" :aria-label="$t('搜索本机进程')" type-to-search />
          <select v-model="showParentTree" class="select-sm min-w-[110px]" :aria-label="$t('展示方式')">
            <option :value="true">{{ $t('父子树') }}</option>
            <option :value="false">{{ $t('平铺列表') }}</option>
          </select>
          <select v-model="sortKey" class="select-sm min-w-[130px]" :aria-label="$t('排序字段')">
            <option value="memoryRss">{{ $t('内存占用') }}</option>
            <option value="cpuPercent">{{ $t('CPU 占用') }}</option>
            <option value="ioBPS">{{ $t('I/O 速率') }}</option>
            <option v-if="showGPUColumn" value="gpuMemoryBytes">{{ $t('GPU 显存') }}</option>
            <option value="createTime">{{ $t('启动时间') }}</option>
            <option value="pid">{{ $t('进程 ID') }}</option>
            <option value="name">{{ $t('进程名称') }}</option>
          </select>
          <button class="btn btn-secondary btn-square" :title="sortDescending ? $t('降序排列') : $t('升序排列')" @click="toggleSortDirection()">
            <i :class="['fas', sortDescending ? 'fa-arrow-down' : 'fa-arrow-up', 'text-sm']"></i>
          </button>
          <button class="btn btn-secondary" :disabled="loading" :aria-busy="loading" @click="loadProcesses()">
            <i :class="loading ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('刷新') }}
          </button>
        </div>
      </div>

      <div class="toolbar-mobile mb-3">
        <div class="title-group flex-1">
          <div class="page-icon bg-primary-500">
            <i class="fas fa-microchip text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('进程管理') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('本机进程') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :title="sortDescending ? $t('降序排列') : $t('升序排列')" @click="toggleSortDirection()">
            <i :class="['fas', sortDescending ? 'fa-arrow-down' : 'fa-arrow-up', 'text-sm']"></i>
          </button>
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" :disabled="loading" :aria-busy="loading" @click="loadProcesses()">
            <i :class="['fas text-sm', loading ? 'fa-spinner fa-spin' : 'fa-rotate']" aria-hidden="true"></i>
          </button>
        </div>
      </div>
      <div class="mobile-search inline-info -mx-4 -mb-3 border-b-0 flex-wrap">
        <PageSearch v-model="searchText" class="min-w-32 flex-1" search-key="local-process" :placeholder="$t('搜索进程名、PID 或用户...')" :aria-label="$t('搜索本机进程')" width-class="w-full" />
        <div class="inline-info">
          <select v-model="showParentTree" class="w-20 select-sm" :aria-label="$t('展示方式')">
            <option :value="true">{{ $t('父子树') }}</option>
            <option :value="false">{{ $t('平铺') }}</option>
          </select>
          <select v-model="sortKey" class="w-24 select-sm" :aria-label="$t('排序字段')">
            <option value="memoryRss">{{ $t('内存') }}</option>
            <option value="cpuPercent">CPU</option>
            <option value="ioBPS">I/O</option>
            <option v-if="showGPUColumn" value="gpuMemoryBytes">GPU</option>
            <option value="createTime">{{ $t('启动') }}</option>
            <option value="pid">PID</option>
            <option value="name">{{ $t('名称') }}</option>
          </select>
        </div>
      </div>
    </div>

    <PageState v-if="loading && processes.length === 0" loading />

    <PageState v-else-if="filteredProcesses.length === 0" icon="fa-microchip" :title="processes.length === 0 ? $t('未获取到进程') : $t('未找到匹配进程')" :description="processes.length === 0 ? $t('请刷新重试') : $t('尝试更换关键词或清空搜索条件')" />

    <template v-else>
      <div v-if="desktop" v-memo="[filteredProcesses, showGPUColumn, canKill, portal.locale]" class="card-table card-table-desktop">
        <table class="data-table">
          <thead>
            <tr class="data-table-heading">
              <th class="w-28 th">{{ showParentTree ? 'PID / PPID' : 'PID' }}</th>
              <th class="th">{{ showParentTree ? $t('进程树') : $t('进程') }}</th>
              <th class="w-24 th">{{ $t('用户') }}</th>
              <th class="w-20 th">CPU</th>
              <th class="w-36 th">{{ $t('内存') }}</th>
              <th class="w-36 th">I/O</th>
              <th v-if="showGPUColumn" class="w-36 th">GPU</th>
              <th class="w-36 th">{{ $t('启动时间') }}</th>
              <th v-if="canKill" class="w-40 th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="data-table-body">
            <tr v-for="row in filteredProcesses" :key="row.process.pid" class="data-table-row">
              <td class="px-4 py-3 font-mono text-xs text-slate-600">
                <span class="block">{{ row.process.pid }}</span>
                <span v-if="showParentTree && row.process.ppid > 0" class="text-slate-400">PPID {{ row.process.ppid }}</span>
              </td>
              <td class="px-4 py-3 max-w-[320px]">
                <div class="inline-info process-tree-indent" :style="showParentTree ? { '--process-indent': processIndent(row.depth) } : undefined">
                  <i v-if="showParentTree && row.depth" class="fas fa-turn-down text-xs text-slate-300 flex-shrink-0" aria-hidden="true"></i>
                  <div class="row-icon bg-primary-400">
                    <i class="fas fa-microchip text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ row.process.name || '-' }}</span>
                    <span v-if="row.process.cmdline" class="item-subtitle">{{ row.process.cmdline }}</span>
                  </div>
                </div>
              </td>
              <td class="td-text">{{ row.process.username || '-' }}</td>
              <td class="td-text whitespace-nowrap">
                <span class="block">{{ formatCPUTime(row.process.cpuMillis) }}</span>
                <span class="block text-xs text-slate-400">{{ formatPercent(row.process.cpuPercent) }}</span>
              </td>
              <td class="td-text whitespace-nowrap">
                <span class="block">{{ formatMemory(row.process.memoryRss) }}</span>
                <span class="block text-xs text-slate-400">{{ formatPercent(row.process.memoryPercent) }}</span>
              </td>
              <td class="td-text">
                <span class="block">{{ $t('读') }} {{ formatIORate(row.process.ioReadBps) }}</span>
                <span class="block text-xs text-slate-400">{{ $t('写') }} {{ formatIORate(row.process.ioWriteBps) }}</span>
              </td>
              <td v-if="showGPUColumn" class="td-text max-w-[9rem]">
                <span class="block whitespace-nowrap">{{ formatGPUMemory(row.process) }}</span>
                <span class="block text-xs text-slate-400 truncate" :title="formatGPUDetail(row.process)">{{ formatGPUDetail(row.process) }}</span>
              </td>
              <td class="td-text">{{ formatStartTime(row.process.createTime) }}</td>
              <td v-if="canKill" class="px-4 py-3">
                <div class="table-actions">
                  <button class="btn-icon btn-icon-amber" :title="$t('终止进程')" :aria-label="$t('终止进程')" @click="openKill(row.process)">
                    <i class="fas fa-stop text-xs"></i>
                  </button>
                  <button class="btn-icon btn-icon-red" :title="$t('强制终止')" :aria-label="$t('强制终止')" @click="openKill(row.process, true)">
                    <i class="fas fa-skull-crossbones text-xs"></i>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else v-memo="[filteredProcesses, canKill, portal.locale]" class="card-list-mobile">
        <div v-for="row in filteredProcesses" :key="row.process.pid" class="card-interactive">
          <div class="card-info-row process-tree-indent" :style="showParentTree ? { '--process-indent': processIndent(row.depth) } : undefined">
            <i v-if="showParentTree && row.depth" class="fas fa-turn-down text-xs text-slate-300 flex-shrink-0" aria-hidden="true"></i>
            <div class="list-icon bg-primary-400">
              <i class="fas fa-microchip text-white text-base"></i>
            </div>
            <div class="min-w-0">
              <span class="item-title-sm">{{ row.process.name || '-' }}</span>
              <span class="item-subtitle">PID {{ row.process.pid }}<template v-if="showParentTree && row.process.ppid > 0"> · PPID {{ row.process.ppid }}</template> · {{ row.process.username || '-' }}</span>
            </div>
          </div>
          <div class="card-prop-row-start">
            <span class="prop-label-start">CPU</span>
            <span class="text-xs text-slate-500">
              <span class="block">{{ formatCPUTime(row.process.cpuMillis) }}</span>
              <span class="block text-slate-400 mt-0.5">{{ formatPercent(row.process.cpuPercent) }}</span>
            </span>
          </div>
          <div class="card-prop-row-start">
            <span class="prop-label-start">{{ $t('内存') }}</span>
            <span class="text-xs text-slate-500">
              <span class="block">{{ formatMemory(row.process.memoryRss) }}</span>
              <span class="block text-slate-400 mt-0.5">{{ formatPercent(row.process.memoryPercent) }}</span>
            </span>
          </div>
          <div class="card-prop-row">
            <span class="prop-label">I/O</span>
            <span class="text-xs text-slate-500">{{ $t('读') }} {{ formatIORate(row.process.ioReadBps) }} {{ $t('· 写') }} {{ formatIORate(row.process.ioWriteBps) }}</span>
          </div>
          <div v-if="usesGPU(row.process)" class="card-prop-row">
            <span class="prop-label">GPU</span>
            <span class="text-xs text-slate-500">{{ formatGPUMemory(row.process) }} · {{ formatGPUDetail(row.process) }}</span>
          </div>
          <div class="card-prop-row">
            <span class="prop-label">{{ $t('启动') }}</span>
            <span class="text-xs text-slate-500">{{ formatStartTime(row.process.createTime) }}</span>
          </div>
          <div v-if="canKill" class="card-actions">
            <button class="btn-icon btn-icon-amber" :title="$t('终止进程')" @click="openKill(row.process)">
              <i class="fas fa-stop text-xs"></i><span class="text-xs ml-1">{{ $t('终止') }}</span>
            </button>
            <button class="btn-icon btn-icon-red" :title="$t('强制终止')" @click="openKill(row.process, true)">
              <i class="fas fa-skull-crossbones text-xs"></i><span class="text-xs ml-1">{{ $t('强制终止') }}</span>
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
