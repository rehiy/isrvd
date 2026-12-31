<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { SwarmInfo, SwarmResourcesResult } from '@/service/types'

import { POLL_INTERVAL, displayLocale } from '@/helper/format'
import { NODE_LIST_PERM } from '@/helper/node'

import ResourceTrendCard from './resource-trend-card.vue'
import { mergeSwarmHistory, swarmTrendPoints, uniqueSwarmSources } from './swarm-history'
import type { SwarmServiceTrend } from './swarm-history'

@Component({ components: { ResourceTrendCard } })
class SwarmOverview extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    swarmInfo: SwarmInfo | null = null
    private infoRequest: Promise<void> | null = null
    trendLoading = false
    trendFailed = false
    services: SwarmServiceTrend[] = []
    ranking: 'cpu' | 'memory' = 'cpu'
    range = 300
    private request: AbortController | null = null
    private timer: ReturnType<typeof setInterval> | null = null
    private historyRange = 0
    private historyByNode = new Map<string, SwarmResourcesResult>()
    private historyReady = new Set<string>()

    readonly rankings = [{ key: 'cpu', label: 'CPU' }, { key: 'memory', label: '内存' }] as const
    readonly ranges = [{ label: '5分钟', seconds: 300 }, { label: '1小时', seconds: 3600 }, { label: '6小时', seconds: 21600 }]

    readonly statCards = [
        { key: 'nodes', label: '总节点数', icon: 'fa-server' },
        { key: 'roles', label: 'Manager / Worker', icon: 'fa-circle-nodes' },
        { key: 'services', label: '服务总数', icon: 'fa-cubes' },
        { key: 'tasks', label: '任务总数', icon: 'fa-tasks' },
    ] as const

    // ─── 计算属性 ───
    // 集群创建日期
    get createdDate() {
        const date = new Date(this.swarmInfo?.createdAt ?? '')
        return Number.isFinite(date.getTime()) ? date.toLocaleDateString(displayLocale()) : ''
    }

    // 是否可查看服务用量
    get canMonitor() {
        return this.portal.hasPerm('GET /api/monitor/swarm') && this.portal.hasPerm('GET /api/swarm/tasks')
    }

    // 是否有任务缺少用量数据
    get partial() {
        return this.services.some(service => service.latest.cpuSamples !== service.running || service.latest.memorySamples !== service.running)
    }

    // 最新样本的时间
    get trendEnd() {
        return this.services.reduce((end, service) => Math.max(end, service.latest.ts), 0)
    }

    // 用量最高的服务
    get topServices() {
        const cpu = this.ranking === 'cpu'
        const samples = cpu ? 'cpuSamples' : 'memorySamples'
        const value = cpu ? 'cpuCores' : 'memoryBytes'
        return this.services.filter(service => service.latest[samples] > 0)
            .sort((a, b) => b.latest[value] - a.latest[value] || a.name.localeCompare(b.name) || a.id.localeCompare(b.id))
            .slice(0, 3).map(service => ({ ...service, points: swarmTrendPoints(service) }))
    }

    // 是否正在加载
    get loading() {
        return this.infoRequest !== null
    }

    // ─── 监听器 ───
    // 切换时间范围后重新加载趋势
    @Watch('range')
    loadHistory() {
        return this.loadTrends(this.range)
    }

    // ─── 方法 ───
    // 页面恢复显示后刷新趋势
    handleVisibilityChange() {
        if (!document.hidden) {
            this.loadTrends(this.range)
        }
    }

    // 刷新集群信息与趋势，进行中的请求不重复发起
    load() {
        if (!this.trendLoading) {
            void this.loadTrends(this.range)
        }
        return this.infoRequest ??= this.loadInfo().finally(() => { this.infoRequest = null })
    }

    // 以有限并发读取各节点的 Swarm 指标，忽略失败的节点。
    async readSources(targets: string[], since: number, signal: AbortSignal) {
        const sources: (SwarmResourcesResult & { target: string })[] = []
        const concurrency = 4
        for (let offset = 0; offset < targets.length && !signal.aborted; offset += concurrency) {
            const results = await Promise.allSettled(targets.slice(offset, offset + concurrency).map(async target => {
                const { payload } = await api.monitorSwarmInspect(since, target, signal)
                return payload && { ...payload, target }
            }))
            for (const result of results) {
                if (result.status === 'fulfilled' && result.value) {
                    sources.push(result.value)
                }
            }
        }
        return sources
    }

    // 加载各节点的实时指标并按需补齐历史，合并为服务趋势。
    async loadTrends(since: number) {
        if (!this.canMonitor) {
            return
        }
        this.request?.abort()
        const request = new AbortController()
        this.request = request
        this.trendLoading = true
        const range = this.range
        try {
            const [{ payload: tasks = [] }, nodes] = await Promise.all([
                api.swarmTaskList(undefined, { signal: request.signal, inlineErrors: true }),
                this.portal.hasPerm('GET /api/swarm/nodes') ? api.swarmMonitorNodes(request.signal).catch(() => undefined) : undefined,
            ])
            const clusterNodes = new Set([...tasks.map(task => task.nodeID), ...(nodes?.payload?.map(node => node.id) ?? [])])
            const hasRunningTasks = tasks.some(task => task.state === 'running')
            const ids = new Set([this.portal.currentNodeId])
            if (hasRunningTasks && this.portal.hasPerm(NODE_LIST_PERM)) {
                await this.portal.nodeLoad(true)
                ids.add('')
                for (const node of this.portal.nodes) {
                    if (node.status === 'active' && node.online) {
                        ids.add(node.id)
                    }
                }
            }

            const targets = hasRunningTasks ? [...ids] : []
            const sources = await this.readSources(targets, since, request.signal)
            const live = uniqueSwarmSources(sources.filter(source => clusterNodes.has(source.nodeID)))
            const sameRange = this.historyRange === range
            const historyByNode = new Map(sameRange ? this.historyByNode : undefined)
            const historyReady = new Set(sameRange ? [...this.historyReady].filter(id => live.has(id)) : [])
            const refresh = [...live.keys()].some(id => !historyReady.has(id))
            // 补拉所有可用节点的同一窗口，避免只恢复掉线节点后仍无法对齐这段历史。
            const histories = since > 0 ? live : refresh
                ? uniqueSwarmSources(await this.readSources([...live.values()].map(source => source.target), range, request.signal)) : []
            for (const [id, source] of histories) {
                historyByNode.set(id, source)
                historyReady.add(id)
            }
            if (!request.signal.aborted) {
                this.historyRange = range
                this.historyByNode = historyByNode
                this.historyReady = historyReady
                this.services = mergeSwarmHistory(tasks, live.values(), historyByNode.values(), this.services, range, clusterNodes)
                this.trendFailed = targets.length > 0 && live.size === 0
            }
        } catch {
            if (!request.signal.aborted) {
                this.trendFailed = true
            }
        } finally {
            if (!request.signal.aborted) {
                this.trendLoading = false
            }
        }
    }

    // 加载集群信息，失败时显示空状态
    private async loadInfo() {
        try {
            if (!this.portal.hasPerm('GET /api/swarm/info')) {
                this.swarmInfo = null
                return
            }
            const payload = (await api.swarmInfo()).payload
            this.swarmInfo = payload && Object.keys(payload).length ? { ...payload } : null
        } catch {
            this.swarmInfo = null
        }
    }

    // ─── 生命周期 ───
    mounted() {
        this.load()
        document.addEventListener('visibilitychange', this.handleVisibilityChange)
        this.timer = setInterval(() => {
            if (!document.hidden && !this.trendLoading) {
                this.loadTrends(this.trendFailed ? this.range : 0)
            }
        }, POLL_INTERVAL * 6)
    }

    beforeUnmount() {
        this.request?.abort()
        document.removeEventListener('visibilitychange', this.handleVisibilityChange)
        if (this.timer) {
            clearInterval(this.timer)
        }
    }
}

export default toNative(SwarmOverview)
</script>

<template>
  <div>
    <header class="resource-section-header mb-4">
      <div class="resource-section-heading">
        <span class="row-icon resource-service-icon"><i class="fas fa-circle-nodes" aria-hidden="true"></i></span>
        <h2 class="resource-section-title">{{ $t('Swarm 集群') }}</h2>
      </div>
      <div v-if="canMonitor && services.length" class="ml-auto flex w-full flex-wrap items-center justify-between gap-2 sm:w-auto sm:justify-end">
        <div class="tab-group" :aria-label="$t('资源占用前三名')" role="group">
          <button
            v-for="item in rankings" :key="item.key" type="button"
            :class="['tab-btn max-sm:px-2', ranking === item.key ? 'tab-btn-active' : 'tab-btn-inactive']"
            :aria-pressed="ranking === item.key" @click="ranking = item.key"
          >
            {{ $t(item.label) }}
          </button>
        </div>
        <div class="tab-group" :aria-label="$t('时间范围')" role="group">
          <button
            v-for="item in ranges" :key="item.seconds" type="button"
            :class="['tab-btn max-sm:px-2', range === item.seconds ? 'tab-btn-active' : 'tab-btn-inactive']"
            :aria-pressed="range === item.seconds" @click="range = item.seconds"
          >
            {{ $t(item.label) }}
          </button>
        </div>
      </div>
    </header>
    <div v-if="loading && !swarmInfo" class="overview-loading">
      <div class="spinner-md"></div>
      <span class="text-slate-400 text-sm">{{ $t('加载中...') }}</span>
    </div>
    <template v-else-if="swarmInfo">
      <div class="overview-stat-grid">
        <div v-for="card in statCards" :key="card.key" class="stat-card min-w-0">
          <div class="page-icon resource-service-icon">
            <i :class="['fas', card.icon]" aria-hidden="true"></i>
          </div>
          <div class="min-w-0 flex-1">
            <p class="resource-service-label">{{ $t(card.label) }}</p>
            <p class="resource-service-value">{{ card.key === 'roles' ? `${swarmInfo.managers} / ${swarmInfo.workers}` : swarmInfo[card.key] }}</p>
          </div>
        </div>
      </div>
      <section v-if="canMonitor && (services.length || trendFailed)" class="mt-4 min-w-0" :aria-label="$t('资源占用前三名')" :aria-busy="trendLoading">
        <p v-if="trendFailed || partial" class="mb-3 text-xs text-amber-700" role="status">
          {{ $t(trendFailed ? '获取监控数据失败' : '部分监控指标暂不可用') }}
        </p>
        <ol v-if="topServices.length" class="flex flex-col gap-3 xl:flex-row" role="list">
          <li v-for="(service, index) in topServices" :key="service.id" class="min-w-0 flex-1">
            <ResourceTrendCard
              :name="service.name" :rank="index + 1" :range="range" :end="trendEnd" :points="service.points" :totals="true"
              :path="portal.hasPerm('GET /api/swarm/service/:id') ? '/swarm/service/' + encodeURIComponent(service.id) : ''"
            >
              <p v-if="service.latest.cpuSamples !== service.running || service.latest.memorySamples !== service.running" class="text-xs text-slate-500">
                CPU {{ service.latest.cpuSamples }}/{{ service.running }} · {{ $t('内存') }} {{ service.latest.memorySamples }}/{{ service.running }}
              </p>
            </ResourceTrendCard>
          </li>
        </ol>
      </section>
      <dl v-if="swarmInfo.clusterID || createdDate" class="resource-service-summary mt-4 border-t border-slate-200/70 pt-3">
        <div v-if="swarmInfo.clusterID">
          <dt class="shrink-0 gap-1 whitespace-nowrap"><i class="fas fa-fingerprint" aria-hidden="true"></i>{{ $t('集群 ID') }}</dt>
          <dd class="min-w-0 shrink truncate font-mono max-sm:text-xs" :title="swarmInfo.clusterID">{{ swarmInfo.clusterID.slice(0, 12) }}</dd>
        </div>
        <div v-if="createdDate">
          <dt class="shrink-0 gap-1 whitespace-nowrap"><i class="fas fa-calendar" aria-hidden="true"></i>{{ $t('创建时间') }}</dt>
          <dd class="min-w-0 shrink truncate max-sm:text-xs" :title="createdDate"><time :datetime="swarmInfo.createdAt">{{ createdDate }}</time></dd>
        </div>
      </dl>
    </template>
    <div v-else class="overview-unavailable">
      <i class="fas fa-circle-nodes text-2xl text-slate-300"></i>
      <div>
        <p class="text-sm font-medium text-slate-600">{{ $t('Swarm 集群未初始化') }}</p>
        <p class="text-xs text-slate-400">{{ $t('请先执行') }} <code class="bg-slate-200 px-1 rounded">docker swarm init</code></p>
      </div>
    </div>
  </div>
</template>
