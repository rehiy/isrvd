<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo } from '@/service/types'

import { POLL_INTERVAL } from '@/helper/format'
import { containerResourceValues, formatMonitorBytes, resourceMeterWidth } from '@/helper/monitor'

interface ContainerReading extends ReturnType<typeof containerResourceValues> {
    receivedAt: number
}

@Component({ emits: ['self-container'] })
class WorkloadsOverview extends Vue {
    resourceMeterWidth = resourceMeterWidth
    portal = usePortal()
    containers: DockerContainerInfo[] | null = null
    readings = new Map<string, ContainerReading>()
    unhealthyIDs: Set<string> | null = null
    ranking: 'cpu' | 'memory' = 'cpu'
    loading = false
    sampling = false
    healthLoading = false
    failed = false
    clock = performance.now()
    readonly rankings = [{ key: 'cpu', label: 'CPU' }, { key: 'memory', label: '内存' }] as const
    private timer: ReturnType<typeof setInterval> | null = null
    private clockTimer: ReturnType<typeof setInterval> | null = null
    private readonly lifetime = new AbortController()

    get canMonitor() {
        return this.portal.hasPerm('GET /api/overview/monitor')
    }

    get canInspect() {
        return this.portal.hasPerm('GET /api/docker/container/:id')
    }

    get runningContainers() {
        return (this.containers ?? []).filter(container => container.state === 'running')
    }

    get sampledContainers() {
        if (!this.canMonitor || this.failed) {
            return []
        }
        return this.runningContainers.flatMap(container => {
            const reading = this.readings.get(container.id)
            return reading && this.clock - reading.receivedAt <= 90_000 ? [{ ...container, ...reading }] : []
        })
    }

    get memorySamples() {
        return this.sampledContainers.filter(container => container.memoryUsage !== null)
    }

    get totalMemory() {
        if (!this.runningContainers.length || this.memorySamples.length !== this.runningContainers.length) {
            return null
        }
        return this.memorySamples.reduce((total, container) => total + (container.memoryUsage ?? 0), 0)
    }

    get anomalyCount() {
        if (this.unhealthyIDs === null) {
            return null
        }
        return (this.containers ?? []).filter(container =>
            container.state === 'restarting' || container.state === 'dead'
            || (container.state === 'running' && this.unhealthyIDs?.has(container.id))
        ).length
    }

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

    get summaryCards() {
        return [
            { label: '运行中', icon: 'fa-play', value: this.runningContainers.length, hint: '' },
            { label: '已停止', icon: 'fa-stop', value: (this.containers ?? []).filter(container => ['exited', 'stopped'].includes(container.state)).length, hint: '' },
            { label: '异常', icon: 'fa-triangle-exclamation', value: this.anomalyCount ?? '—', hint: this.healthLoading ? '加载中...' : this.unhealthyIDs === null ? '健康检查数据不可用' : '重启、终止或不健康' },
            { label: '内存占用', icon: 'fa-memory', value: this.totalMemory === null ? '—' : formatMonitorBytes(this.totalMemory), hint: this.memoryHint },
        ]
    }

    get rankingSamples() {
        const field = this.ranking === 'cpu' ? 'cpuPercent' : 'memoryUsage'
        return this.sampledContainers.filter(container => container[field] !== null)
            .sort((a, b) => (b[field] ?? 0) - (a[field] ?? 0) || (a.name || a.id).localeCompare(b.name || b.id))
    }

    get rankingHint() {
        return this.ranking === 'cpu'
            ? '条形表示 Docker 主机 CPU 占比；CPU 100% 表示占用 1 个逻辑核'
            : '按内存占用排序，条形表示占容器内存上限的比例'
    }

    get topContainers() {
        const isCPU = this.ranking === 'cpu'
        const field = isCPU ? 'cpuPercent' : 'memoryUsage'
        return this.rankingSamples.slice(0, 3).map(container => {
            const value = container[field] ?? 0
            const capacity = isCPU ? container.cpuCores : container.memoryLimit
            const ratio = capacity !== null && capacity > 0 ? value / capacity * (isCPU ? 1 : 100) : null
            const percent = ratio !== null && Number.isFinite(ratio) ? ratio : null
            return {
                id: container.id,
                name: container.name || container.id.slice(0, 12),
                image: container.image,
                path: this.canInspect ? '/docker/container/' + container.id : undefined,
                value: isCPU ? value.toFixed(1) + '%' : formatMonitorBytes(value),
                percent,
                percentText: percent === null ? '—' : percent.toFixed(1) + '%',
                capacityDetail: capacity === null ? '' : isCPU
                    ? `${value.toFixed(1)}% / (${capacity} × 100%)`
                    : `${formatMonitorBytes(value)} / ${formatMonitorBytes(capacity)}`,
            }
        })
    }

    get pausedCount() {
        return (this.containers ?? []).filter(container => container.state === 'paused').length
    }

    async loadHealth() {
        const { signal } = this.lifetime
        this.healthLoading = true
        try {
            const { payload } = await api.dockerContainerList(true, { health: ['unhealthy'] }, { signal, timeout: 5000, inlineErrors: true })
            if (!signal.aborted) {
                this.unhealthyIDs = Array.isArray(payload) ? new Set(payload.map(container => container.id)) : null
            }
        } catch {
            if (!signal.aborted) {
                this.unhealthyIDs = null
            }
        } finally {
            this.healthLoading = false
        }
    }

    async loadReadings() {
        const { signal } = this.lifetime
        if (!this.canMonitor) {
            this.readings.clear()
            return
        }
        const containers = this.runningContainers
        const readings = new Map<string, ContainerReading>()
        let index = 0
        this.sampling = containers.length > 0
        try {
            await Promise.all(Array.from({ length: Math.min(4, containers.length) }, async () => {
                while (!signal.aborted && !document.hidden && index < containers.length) {
                    const container = containers[index++]
                    try {
                        const { payload } = await api.overviewMonitor({ type: 'container', id: container.id, since: 0 }, { signal, timeout: 5000, inlineErrors: true })
                        if (!signal.aborted && payload?.data && Number.isFinite(payload.ts)) {
                            readings.set(container.id, { receivedAt: performance.now(), ...containerResourceValues(payload) })
                        }
                    } catch {
                        if (signal.aborted) {
                            return
                        }
                    }
                }
            }))
            if (!signal.aborted) {
                this.readings = readings
                this.clock = performance.now()
            }
        } finally {
            this.sampling = false
        }
    }

    async load() {
        if (this.loading) {
            return
        }
        const { signal } = this.lifetime
        this.loading = true
        this.clock = performance.now()
        try {
            const { payload } = await api.dockerContainerList(true, undefined, { signal, timeout: 10000 })
            if (signal.aborted) {
                return
            }
            if (!Array.isArray(payload)) {
                throw new Error('Invalid container list')
            }
            this.containers = payload
            this.failed = false
            this.$emit('self-container', payload.find(container => container.isSelf) ?? null)
            await Promise.all([this.loadHealth(), this.loadReadings()])
        } catch {
            if (!signal.aborted) {
                this.failed = true
                this.readings.clear()
                this.unhealthyIDs = null
                this.$emit('self-container', null)
            }
        } finally {
            this.loading = false
        }
    }

    handleVisibility() {
        this.clock = performance.now()
        if (!document.hidden) {
            this.load()
        }
    }

    mounted() {
        this.load()
        document.addEventListener('visibilitychange', this.handleVisibility)
        this.timer = setInterval(this.handleVisibility, POLL_INTERVAL * 6)
        this.clockTimer = setInterval(() => { this.clock = performance.now() }, POLL_INTERVAL)
    }

    unmounted() {
        this.lifetime.abort()
        document.removeEventListener('visibilitychange', this.handleVisibility)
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
    <div class="resource-section-header">
      <div class="resource-section-heading flex-wrap">
        <span class="row-icon resource-service-icon"><i class="fab fa-docker"></i></span>
        <h2 class="resource-section-title">{{ $t('Docker 服务') }}</h2>
        <span v-if="pausedCount" class="badge-sm badge-muted tabular-nums">{{ $t('暂停 {0}', pausedCount) }}</span>
        <span v-if="loading" class="spinner-sm" aria-hidden="true"></span>
      </div>
    </div>
    <p v-if="failed" class="mt-3 text-sm text-amber-700">{{ $t('获取容器列表失败') }}</p>
    <div v-if="!containers && !failed" class="overview-loading">
      <span class="spinner-md"></span><span class="text-sm text-slate-500">{{ $t('加载中...') }}</span>
    </div>
    <template v-else-if="containers">
      <div class="mt-4 grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-3">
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
      <section class="panel-frame workload-ranking mt-4" :aria-label="$t('资源占用前三名')" :aria-busy="sampling">
        <div class="workload-ranking-summary">
          <div class="min-w-0">
            <div class="workload-ranking-heading">
              <span class="workload-ranking-kicker" aria-hidden="true">TOP <strong>3</strong></span>
              <span
                v-if="canMonitor && runningContainers.length && rankingSamples.length < runningContainers.length"
                class="badge-xs badge-warning tabular-nums" role="status"
                :title="$t('已采集 {0} / {1} 个运行中容器', rankingSamples.length, runningContainers.length)"
                :aria-label="$t('已采集 {0} / {1} 个运行中容器', rankingSamples.length, runningContainers.length)"
              >
                {{ rankingSamples.length }} / {{ runningContainers.length }}
              </span>
              <span v-if="sampling" class="spinner-sm" aria-hidden="true"></span>
            </div>
            <h3 class="resource-section-title mt-1.5">{{ $t('资源占用前三名') }}</h3>
          </div>
          <div class="tab-group w-fit" :aria-label="$t('资源占用前三名')" role="group">
            <button
              v-for="item in rankings" :key="item.key" type="button"
              :class="['tab-btn-text', ranking === item.key ? 'tab-btn-active workload-ranking-tab-active' : 'tab-btn-inactive']"
              :aria-pressed="ranking === item.key"
              @click="ranking = item.key"
            >
              {{ $t(item.label) }}
            </button>
          </div>
          <p v-if="topContainers.length" class="workload-ranking-hint">{{ $t(rankingHint) }}</p>
        </div>
        <ol v-if="topContainers.length" class="workload-ranking-list">
          <li v-for="(container, index) in topContainers" :key="container.id">
            <component
              :is="container.path ? 'RouterLink' : 'div'" :to="container.path"
              class="workload-ranking-row"
            >
              <span class="workload-ranking-position" aria-hidden="true">{{ String(index + 1).padStart(2, '0') }}</span>
              <span class="workload-ranking-identity">
                <span class="item-title-sm" :title="container.name">{{ container.name }}</span>
                <span class="item-subtitle-mono" :title="container.image || container.id">{{ container.image || container.id.slice(0, 12) }}</span>
              </span>
              <div class="workload-ranking-gauge" :title="container.capacityDetail || $t('暂无监控数据')">
                <span class="workload-ranking-ratio">
                  <span>{{ $t(ranking === 'cpu' ? '主机占比' : '上限占比') }}</span>
                  <span class="font-mono tabular-nums">{{ container.percentText }}</span>
                </span>
                <div class="resource-meter h-1.5" aria-hidden="true">
                  <span :style="{ width: resourceMeterWidth(container.percent) }"></span>
                </div>
              </div>
              <span class="workload-ranking-value">{{ container.value }}</span>
              <i v-if="container.path" class="fas fa-chevron-right workload-ranking-arrow" aria-hidden="true"></i>
            </component>
          </li>
        </ol>
        <div v-else class="workload-ranking-empty" role="status">
          <i :class="['fas', canMonitor ? 'fa-chart-simple' : 'fa-lock']" class="text-slate-400" aria-hidden="true"></i>
          <p>{{ $t(!canMonitor ? '无容器监控权限' : !runningContainers.length ? '暂无运行中容器' : sampling ? '加载中...' : '暂无监控数据') }}</p>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
@reference "../../../assets/style.css";

@layer theme, base, components, utilities;

@layer components {
    .workload-ranking {
        @apply grid min-w-0;
        --ranking-color: var(--service-color, var(--color-blue-600));
    }

    .workload-ranking-summary {
        @apply grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 border-b border-slate-200/70 bg-slate-50/60 p-4;
    }

    .workload-ranking-heading {
        @apply flex flex-wrap items-center gap-2;
    }

    .workload-ranking-kicker {
        @apply font-mono text-[11px] font-medium tracking-[0.16em];
        color: var(--ranking-color);
    }

    .workload-ranking-kicker strong {
        @apply text-base font-semibold;
    }

    .workload-ranking-tab-active {
        color: var(--ranking-color);
    }

    .workload-ranking-summary button:focus-visible {
        @apply outline-2 outline-offset-2;
        outline-color: var(--ranking-color);
    }

    .workload-ranking-hint {
        @apply col-span-2 text-[11px] leading-relaxed text-slate-500;
    }

    .workload-ranking-list {
        @apply min-w-0 px-3;
    }

    .workload-ranking-list li + li {
        @apply border-t border-slate-200/60;
    }

    .workload-ranking-row {
        @apply grid min-w-0 items-center gap-x-3 gap-y-2 rounded-lg px-1 py-3.5;
        grid-template-columns: 1.75rem minmax(0, 1fr) auto 0.5rem;
        --metric-color: var(--ranking-color);
    }

    .workload-ranking-list li:nth-child(2) {
        --ranking-color: color-mix(in srgb, var(--service-color, var(--color-blue-600)) 65%, var(--color-slate-400));
    }

    .workload-ranking-list li:nth-child(3) {
        --ranking-color: color-mix(in srgb, var(--service-color, var(--color-blue-600)) 40%, var(--color-slate-400));
    }

    a.workload-ranking-row {
        @apply transition-colors motion-reduce:transition-none;
    }

    a.workload-ranking-row:hover,
    a.workload-ranking-row:focus-visible {
        background: var(--service-tint, var(--color-blue-50));
    }

    a.workload-ranking-row:focus-visible {
        @apply outline-2 -outline-offset-2;
        outline-color: var(--service-color, var(--color-blue-600));
    }

    .workload-ranking-position {
        @apply self-start pt-0.5 font-mono text-sm font-medium tabular-nums;
        color: var(--ranking-color);
    }

    .workload-ranking-identity {
        @apply min-w-0;
    }

    .workload-ranking-gauge {
        @apply col-span-2 col-start-2 row-start-2 min-w-0 space-y-1.5;
    }

    .workload-ranking-ratio {
        @apply flex items-center justify-between gap-2 text-[11px] leading-tight text-slate-500;
    }

    .workload-ranking-value {
        @apply col-start-3 row-start-1 whitespace-nowrap font-mono text-base font-semibold tracking-tight text-slate-800 tabular-nums;
    }

    .workload-ranking-arrow {
        @apply col-start-4 row-start-1 text-[9px] text-slate-400;
    }

    .workload-ranking-empty {
        @apply flex min-h-36 flex-col items-center justify-center gap-3 px-4 py-6 text-center text-sm text-slate-500;
    }

    @media (min-width: 40rem) {
        .workload-ranking-row {
            @apply gap-x-4 px-2 py-4;
            grid-template-columns: 1.75rem minmax(0, 1fr) minmax(7rem, 1.1fr) 7rem 0.5rem;
        }

        .workload-ranking-position {
            @apply self-center pt-0;
        }

        .workload-ranking-gauge {
            @apply col-span-1 col-start-3 row-start-1;
        }

        .workload-ranking-value {
            @apply col-start-4 text-right text-lg;
        }

        .workload-ranking-arrow {
            @apply col-start-5;
        }
    }

    @media (min-width: 80rem) {
        .workload-ranking {
            grid-template-columns: 13rem minmax(0, 1fr);
        }

        .workload-ranking-summary {
            @apply flex flex-col items-start justify-center gap-3 border-r border-b-0;
        }

        .workload-ranking-list {
            @apply self-center px-4;
        }
    }
}
</style>
