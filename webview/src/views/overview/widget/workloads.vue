<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo } from '@/service/types'

import { POLL_INTERVAL } from '@/helper/format'
import { containerResourceValues, formatMonitorBytes } from '@/helper/monitor'

import WorkloadTrend from './workload-trend.vue'

interface ContainerReading extends ReturnType<typeof containerResourceValues> {
    expiresAt: number
    ts: number
    historyID: string
}

@Component({ components: { WorkloadTrend }, emits: ['self-container'] })
class WorkloadsOverview extends Vue {
    portal = usePortal()
    containers: DockerContainerInfo[] | null = null
    readings = new Map<string, ContainerReading>()
    unhealthyIDs: Set<string> | null = null
    ranking: 'cpu' | 'memory' = 'cpu'
    trendRange = 300
    sampling = false
    healthLoading = false
    failed = false
    clock = performance.now()
    readonly rankings = [{ key: 'cpu', label: 'CPU' }, { key: 'memory', label: '内存' }] as const
    readonly trendRanges = [{ label: '5分钟', seconds: 300 }, { label: '1小时', seconds: 3600 }, { label: '6小时', seconds: 21600 }]
    private timer: ReturnType<typeof setInterval> | null = null
    private clockTimer: ReturnType<typeof setInterval> | null = null
    private readonly lifetime = new AbortController()
    private listRequest: Promise<void> | null = null
    private healthRequest: AbortController | null = null
    private sampleRequest: AbortController | null = null
    private pendingReadings = new Map<string, ContainerReading>()

    // 是否正在加载
    get loading() {
        return this.listRequest !== null
    }

    // 是否可查看容器用量
    get canMonitor() {
        return this.portal.hasPerm('GET /api/monitor/container') || this.portal.hasPerm('GET /api/monitor/containers')
    }

    // 是否可打开容器详情
    get canInspect() {
        return this.portal.hasPerm('GET /api/docker/container/:id')
    }

    // 运行中的容器
    get runningContainers() {
        return (this.containers ?? []).filter(container => container.state === 'running')
    }

    // 运行中的容器 ID
    get runningIDs() {
        return new Set(this.runningContainers.map(container => container.id))
    }

    // 已取得用量的容器
    get sampledContainers() {
        if (!this.canMonitor || this.failed) {
            return []
        }
        return this.runningContainers.flatMap(container => {
            const reading = this.readings.get(container.id)
            return reading && this.clock <= reading.expiresAt ? [{ ...container, ...reading }] : []
        })
    }

    // 已取得内存用量的容器
    get memorySamples() {
        return this.sampledContainers.filter(container => container.memoryUsage !== null)
    }

    // 总内存用量，数据不完整时为空
    get totalMemory() {
        if (!this.runningContainers.length || this.memorySamples.length !== this.runningContainers.length) {
            return null
        }
        return this.memorySamples.reduce((total, container) => total + (container.memoryUsage ?? 0), 0)
    }

    // 异常容器数，健康状态未知时为空
    get anomalyCount() {
        if (this.unhealthyIDs === null) {
            return null
        }
        return (this.containers ?? []).filter(container =>
            container.state === 'restarting' || container.state === 'dead'
            || (container.state === 'running' && this.unhealthyIDs?.has(container.id))
        ).length
    }

    // 说明内存总量的统计口径，或无法统计的原因。
    get memoryHint() {
        if (!this.canMonitor) {
            return '无容器监控权限'
        }
        if (!this.runningContainers.length) {
            return '暂无运行中容器'
        }
        if (this.totalMemory !== null) {
            return '已扣除非活跃文件缓存'
        }
        if (this.sampling) {
            return '加载中...'
        }
        return this.memorySamples.length ? '采集不完整，未计算总量' : '暂无监控数据'
    }

    // 容器状态统计
    get summaryCards() {
        return [
            { label: '运行中', icon: 'fa-play', value: this.runningContainers.length, hint: '' },
            { label: '已停止', icon: 'fa-stop', value: (this.containers ?? []).filter(container => ['exited', 'stopped'].includes(container.state)).length, hint: '' },
            { label: '异常', icon: 'fa-triangle-exclamation', value: this.anomalyCount ?? '—', hint: this.healthLoading ? '加载中...' : this.unhealthyIDs === null ? '健康检查数据不可用' : '重启、终止或不健康' },
            { label: '内存占用', icon: 'fa-memory', value: this.totalMemory === null ? '—' : formatMonitorBytes(this.totalMemory), hint: this.memoryHint },
        ]
    }

    // 按当前指标排序的容器
    get rankingSamples() {
        const field = this.ranking === 'cpu' ? 'cpuPercent' : 'memoryUsage'
        return this.sampledContainers.filter(container => container[field] !== null)
            .sort((a, b) => (b[field] ?? 0) - (a[field] ?? 0) || (a.name || a.id).localeCompare(b.name || b.id))
    }

    // 用量最高的三个容器
    get topContainers() {
        return this.rankingSamples.slice(0, 3).map(container => ({
            ...container,
            name: container.name || container.id.slice(0, 12),
            path: this.canInspect ? '/docker/container/' + container.id : undefined,
        }))
    }

    // 已暂停的容器数
    get pausedCount() {
        return (this.containers ?? []).filter(container => container.state === 'paused').length
    }

    // 加载不健康的容器，读取失败时视为未知。
    async loadHealth(signal: AbortSignal) {
        this.healthLoading = true
        try {
            const { payload } = await api.dockerUnhealthyList(signal)
            if (!signal.aborted) {
                this.unhealthyIDs = Array.isArray(payload) ? new Set(payload.map(container => container.id)) : null
            }
        } catch {
            if (!signal.aborted) {
                this.unhealthyIDs = null
            }
        } finally {
            if (!signal.aborted) {
                this.healthLoading = false
            }
        }
    }

    // 取消采样并丢弃未完成的结果
    private stopSampling() {
        this.sampleRequest?.abort()
        this.sampleRequest = null
        this.pendingReadings.clear()
        this.sampling = false
    }

    // 刷新容器指标，优先读取快照，不可用时逐个采集。
    async loadReadings() {
        const containers = this.runningContainers
        if (!this.canMonitor || !containers.length) {
            this.stopSampling()
            this.readings.clear()
            return
        }
        for (const id of this.readings.keys()) {
            if (!this.runningIDs.has(id)) {
                this.readings.delete(id)
            }
        }
        // 逐个实时查询可能跨越多个列表刷新周期，不要让队尾容器一直排不到。
        if (this.sampleRequest || document.hidden) {
            return
        }
        this.sampleRequest = new AbortController()
        const { signal } = this.sampleRequest
        this.sampling = true
        try {
            const snapshot = await this.loadSnapshotReadings(containers, signal)
            if (signal.aborted) {
                return
            }
            if (snapshot) {
                this.readings = snapshot
                this.clock = performance.now()
            } else {
                await this.loadLiveReadings(containers, signal)
            }
        } catch {
            // 保留尚未过期的已有样本，等待下次刷新。
        } finally {
            if (!signal.aborted) {
                this.flushReadings()
                this.sampleRequest = null
                this.sampling = false
            }
        }
    }

    // 批量更新排行，避免每个响应都触发重新排序和趋势图查询。
    private flushReadings() {
        this.clock = performance.now()
        for (const [id, reading] of this.pendingReadings) {
            if (this.runningIDs.has(id)) {
                this.readings.set(id, reading)
            }
        }
        this.pendingReadings.clear()
    }

    // 读取容器指标快照，无权限或未启用监控时返回 null。
    private async loadSnapshotReadings(containers: DockerContainerInfo[], signal: AbortSignal) {
        if (!this.portal.hasPerm('GET /api/monitor/containers')) {
            return null
        }
        const { payload } = await api.monitorContainerList(signal)
        if (signal.aborted) {
            return new Map<string, ContainerReading>()
        }
        if (!payload) {
            throw new Error('Missing container snapshot')
        }
        if (!payload.enabled) {
            return null
        }
        const receivedAt = performance.now()
        const readings = new Map<string, ContainerReading>()
        const runningIDs = new Set(containers.map(container => container.id))
        const ambiguous = new Set<string>()
        for (const sample of payload.samples) {
            // 容器列表可能使用 Docker 的 12 位短 ID，历史查询始终使用样本的完整 ID。
            const id = runningIDs.has(sample.id) ? sample.id : sample.id.slice(0, 12)
            if (!runningIDs.has(id) || ambiguous.has(id)) {
                continue
            }
            if (readings.has(id)) {
                readings.delete(id)
                ambiguous.add(id)
                continue
            }
            const expiresAt = receivedAt + (payload.maxAgeSeconds - Math.max(0, payload.ts - sample.ts)) * 1000
            readings.set(id, {
                expiresAt, ts: sample.ts, historyID: sample.id,
                cpuPercent: sample.cpuPercent ?? null, cpuCores: sample.cpuCores ?? null,
                memoryUsage: sample.memoryUsage ?? null, memoryLimit: sample.memoryLimit ?? null,
            })
        }
        return readings
    }

    // 以有限并发逐个采集容器指标，单个失败不影响其他容器。
    private async loadLiveReadings(containers: DockerContainerInfo[], signal: AbortSignal) {
        if (!this.portal.hasPerm('GET /api/monitor/container')) {
            return
        }
        let index = 0
        await Promise.all(Array.from({ length: Math.min(4, containers.length) }, async () => {
            while (!signal.aborted && !document.hidden && index < containers.length) {
                const container = containers[index++]
                if (!this.runningIDs.has(container.id)) {
                    continue
                }
                try {
                    const { payload } = await api.monitorContainerSample(container.id, signal)
                    if (!signal.aborted && payload?.data && Number.isFinite(payload.ts)) {
                        const statsID = 'id' in payload.data ? payload.data.id : undefined
                        this.pendingReadings.set(container.id, {
                            expiresAt: performance.now() + 90_000, ts: payload.ts, historyID: statsID || container.id,
                            ...containerResourceValues(payload)
                        })
                    }
                } catch {
                    if (signal.aborted) {
                        return
                    }
                }
            }
        }))
    }

    // 刷新容器列表，进行中的请求不重复发起
    load() {
        return this.listRequest ??= this.loadList().finally(() => { this.listRequest = null })
    }

    // 加载容器列表，并触发健康状态和指标刷新。
    private async loadList() {
        const { signal } = this.lifetime
        this.clock = performance.now()
        try {
            const { payload } = await api.dockerContainerList(true, undefined, signal)
            if (signal.aborted) {
                return
            }
            if (!Array.isArray(payload)) {
                throw new Error('Invalid container list')
            }
            this.containers = payload
            this.failed = false
            this.$emit('self-container', payload.find(container => container.isSelf) ?? null)
            this.healthRequest?.abort()
            this.healthRequest = new AbortController()
            void this.loadHealth(this.healthRequest.signal)
            void this.loadReadings()
        } catch {
            if (!signal.aborted) {
                this.healthRequest?.abort()
                this.healthLoading = false
                this.stopSampling()
                this.failed = true
                this.readings.clear()
                this.unhealthyIDs = null
                this.$emit('self-container', null)
            }
        }
    }

    // 页面隐藏时停止采样，恢复显示后刷新
    handleVisibilityChange() {
        this.clock = performance.now()
        if (document.hidden) {
            this.stopSampling()
        } else {
            this.load()
        }
    }

    mounted() {
        this.load()
        document.addEventListener('visibilitychange', this.handleVisibilityChange)
        this.timer = setInterval(this.handleVisibilityChange, POLL_INTERVAL * 6)
        this.clockTimer = setInterval(() => {
            if (!document.hidden) {
                this.flushReadings()
            }
        }, POLL_INTERVAL)
    }

    unmounted() {
        this.lifetime.abort()
        this.healthRequest?.abort()
        this.stopSampling()
        document.removeEventListener('visibilitychange', this.handleVisibilityChange)
        if (this.timer) {
            clearInterval(this.timer)
        }
        if (this.clockTimer) {
            clearInterval(this.clockTimer)
        }
    }
}

export default toNative(WorkloadsOverview)
</script>

<template>
  <div class="min-w-0">
    <header class="resource-section-header mb-4">
      <div class="resource-section-heading flex-wrap">
        <span class="row-icon resource-service-icon"><i class="fab fa-docker" aria-hidden="true"></i></span>
        <h2 class="resource-section-title">{{ $t('Docker 服务') }}</h2>
        <span v-if="pausedCount" class="badge-sm badge-muted tabular-nums">{{ $t('暂停 {0}', pausedCount) }}</span>
        <span
          v-if="canMonitor && runningContainers.length && rankingSamples.length < runningContainers.length"
          class="badge-xs badge-warning tabular-nums" role="status"
          :title="$t('已采集 {0} / {1} 个运行中容器', rankingSamples.length, runningContainers.length)"
          :aria-label="$t('已采集 {0} / {1} 个运行中容器', rankingSamples.length, runningContainers.length)"
        >
          {{ rankingSamples.length }} / {{ runningContainers.length }}
        </span>
        <span v-if="loading && containers" class="spinner size-4 shrink-0 border-2" aria-hidden="true"></span>
      </div>
      <div v-if="canMonitor && runningContainers.length" class="ml-auto flex w-full flex-wrap items-center justify-between gap-2 sm:w-auto sm:justify-end">
        <div class="tab-group" :aria-label="$t('资源占用前三名')" role="group">
          <button
            v-for="item in rankings" :key="item.key" type="button"
            :class="['tab-btn max-sm:px-2', ranking === item.key ? 'tab-btn-active' : 'tab-btn-inactive']"
            :aria-pressed="ranking === item.key" @click="ranking = item.key"
          >
            {{ $t(item.label) }}
          </button>
        </div>
        <div v-if="topContainers.length" class="tab-group" :aria-label="$t('时间范围')" role="group">
          <button
            v-for="item in trendRanges" :key="item.seconds" type="button"
            :class="['tab-btn max-sm:px-2', trendRange === item.seconds ? 'tab-btn-active' : 'tab-btn-inactive']"
            :aria-pressed="trendRange === item.seconds" @click="trendRange = item.seconds"
          >
            {{ $t(item.label) }}
          </button>
        </div>
      </div>
    </header>
    <p v-if="failed" class="mt-3 text-sm text-amber-700">{{ $t('获取容器列表失败') }}</p>
    <div v-if="!containers && !failed" class="overview-loading">
      <span class="spinner-md"></span><span class="text-sm text-slate-500">{{ $t('加载中...') }}</span>
    </div>
    <template v-else-if="containers">
      <div class="overview-stat-grid">
        <div v-for="card in summaryCards" :key="card.label" class="stat-card min-w-0">
          <div class="page-icon resource-service-icon"><i :class="['fas', card.icon]"></i></div>
          <div class="min-w-0 flex-1">
            <p class="resource-service-label" :title="card.hint ? $t(card.hint) : undefined">
              {{ $t(card.label) }}<i v-if="card.value === '—'" class="fas fa-circle-info ml-1 text-slate-400" aria-hidden="true"></i>
            </p>
            <p class="resource-service-value" :title="card.hint ? $t(card.hint) : String(card.value)">{{ card.value }}</p>
          </div>
        </div>
      </div>
      <section class="mt-4 min-w-0" :aria-label="$t('资源占用前三名')" :aria-busy="sampling">
        <ol v-if="topContainers.length" class="flex flex-col gap-3 xl:flex-row" role="list">
          <li v-for="(container, index) in topContainers" :key="container.historyID" class="min-w-0 flex-1">
            <WorkloadTrend :container="container" :rank="index + 1" :range="trendRange" />
          </li>
        </ol>
        <div v-else class="overview-unavailable text-sm text-slate-500" role="status">
          <i :class="['fas', canMonitor ? 'fa-chart-simple' : 'fa-lock']" class="text-slate-400" aria-hidden="true"></i>
          <p>{{ $t(!canMonitor ? '无容器监控权限' : !runningContainers.length ? '暂无运行中容器' : sampling ? '加载中...' : '暂无监控数据') }}</p>
        </div>
      </section>
    </template>
  </div>
</template>
