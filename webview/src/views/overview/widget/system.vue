<script lang="ts">
import type { Chart as LineChart, Point } from 'chart.js'
import { markRaw } from 'vue'
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo, MonitorHostRecord } from '@/service/types'

import Chart, { makeLineDataset, makeMonitorChartOptions, makeMonitorScale } from '@/helper/chart'
import { POLL_INTERVAL, hexToRgba } from '@/helper/format'
import { formatMonitorBytes, hostCpuUsage, monitorCapacity, monitorTimeLabel, resourceMeterWidth, usageLevel, usagePercent } from '@/helper/monitor'

import SystemUpdater from './updater.vue'

@Component({ components: { SystemUpdater } })
class SystemOverview extends Vue {
    resourceMeterWidth = resourceMeterWidth
    portal = usePortal()

    @Prop({ default: null }) readonly selfContainer!: DockerContainerInfo | null

    readonly ranges = [
        { label: '5分钟', seconds: 300 },
        { label: '1小时', seconds: 3600 },
        { label: '6小时', seconds: 21600 }
    ]
    readonly cpuColor = '#0284c7'
    readonly memoryColor = '#7c3aed'
    range = 300
    records: MonitorHostRecord[] = []
    currentReading: MonitorHostRecord | null | undefined = undefined
    latest: MonitorHostRecord | null = null
    version = ''
    sampleTime = monitorTimeLabel
    historyState: 'loading' | 'ready' | 'failed' = 'loading'
    private chart: LineChart<'line', Point[]> | null = null
    private timer: ReturnType<typeof setInterval> | null = null
    private readonly lifetime = new AbortController()
    private historyRequest: AbortController | null = null
    private sampling = false

    @Ref readonly canvas!: HTMLCanvasElement

    get system() {
        return this.latest?.data.system
    }

    get uptime() {
        const seconds = this.system?.uptime
        if (seconds === undefined) {
            return '—'
        }
        const days = Math.floor(seconds / 86400)
        const hours = Math.floor(seconds / 3600) % 24
        const minutes = Math.floor(seconds / 60) % 60
        return days ? `${days}d ${hours}h` : `${hours}h ${minutes}m`
    }

    get networkRates() {
        const latest = this.latest
        if (!latest) {
            return null
        }
        let index = this.records.length - 1
        while (index >= 0 && this.records[index].ts >= latest.ts) {
            index--
        }
        const baseline = this.records[index]
        if (!baseline) {
            return null
        }
        const period = latest.ts - baseline.ts
        const previous = new Map(baseline.data.system.netInterface?.map(item => [item.name, item]))
        let received = 0
        let sent = 0
        let matched = false
        for (const item of latest.data.system.netInterface ?? []) {
            const old = previous.get(item.name)
            if (old && item.bytesRecv >= old.bytesRecv && item.bytesSent >= old.bytesSent) {
                matched = true
                received += item.bytesRecv - old.bytesRecv
                sent += item.bytesSent - old.bytesSent
            }
        }
        const total = received + sent
        return matched ? {
            received: formatMonitorBytes(received / period, true),
            sent: formatMonitorBytes(sent / period, true),
            receivedShare: total > 0 ? received / total * 100 : null
        } : null
    }

    get statCards() {
        const system = this.system
        const memory = monitorCapacity(system?.memoryUsed, system?.memoryTotal)
        const disk = monitorCapacity(system?.diskUsed, system?.diskTotal)
        const cards = [
            {
                label: 'CPU 使用率', icon: 'fa-microchip', percent: hostCpuUsage(system),
                detail: system ? this.$t('{0} 物理 / {1} 逻辑', system.cpuCore, system.cpuCoreLogic) : '—'
            },
            { label: '内存使用', icon: 'fa-memory', ...memory, detail: memory.detail || '—' },
            { label: '磁盘使用率', icon: 'fa-hard-drive', ...disk, detail: disk.detail || this.$t('暂无磁盘数据') }
        ].map(card => ({
            ...card,
            level: usageLevel(card.percent),
            value: card.percent?.toFixed(1) ?? '—',
            unit: card.percent === null ? '' : '%',
            receivedShare: null,
            hasRates: false
        }))
        const network = this.networkRates
        const [download, unit] = network?.received.split(' ') ?? ['—', '']
        return [...cards, {
            label: '网络速率', icon: 'fa-network-wired', level: 'normal', percent: null,
            receivedShare: network?.receivedShare ?? null, hasRates: !!network,
            value: download, unit,
            detail: network?.sent ?? this.$t('等待更多采样')
        }]
    }

    load() {
        return Promise.all([this.loadHistory(), this.sample(), this.loadVersion()])
    }

    async loadHistory() {
        this.historyRequest?.abort()
        const request = new AbortController()
        this.historyRequest = request
        this.historyState = 'loading'
        let records: MonitorHostRecord[]
        try {
            const { payload } = await api.overviewMonitor({ since: this.range }, { signal: request.signal })
            records = payload ?? []
        } catch {
            if (!request.signal.aborted) {
                this.historyState = 'failed'
            }
            return
        }
        if (!request.signal.aborted) {
            this.historyState = 'ready'
            this.storeRecords([...records, ...this.records])
        }
    }

    async sample() {
        if (this.sampling) {
            return
        }
        const { signal } = this.lifetime
        this.sampling = true
        let reading: MonitorHostRecord | null
        try {
            const { payload } = await api.overviewMonitor({ since: 0 }, { signal })
            reading = payload?.data?.system ? payload : null
        } catch {
            reading = null
        } finally {
            this.sampling = false
        }
        if (signal.aborted) {
            return
        }
        this.currentReading = reading
        if (reading) {
            this.latest = reading
            this.storeRecords([...this.records, reading])
        }
    }

    async loadVersion() {
        if (this.portal.hasPerm('GET /api/overview/version')) {
            const { payload } = await api.overviewVersion({ params: { current: 1 }, signal: this.lifetime.signal })
            this.version = payload?.current ?? ''
        }
    }

    storeRecords(records: MonitorHostRecord[]) {
        const distinct = new Map(records.filter(record => record.data?.system).map(record => [record.ts, record]))
        const sorted = [...distinct.values()].sort((a, b) => a.ts - b.ts)
        const cutoff = (sorted[sorted.length - 1]?.ts ?? 0) - this.range
        this.records = sorted.filter(record => record.ts >= cutoff)
        this.drawChart()
    }

    async switchRange(seconds: number) {
        if (this.range !== seconds) {
            this.range = seconds
            this.storeRecords(this.records)
            await this.loadHistory()
        }
    }

    @Watch('portal.locale')
    drawChart() {
        const chart = this.chart
        if (!chart) {
            return
        }
        chart.data.datasets[0].label = this.$t('CPU 使用率')
        chart.data.datasets[0].data = this.records.flatMap(({ ts, data }) => {
            const usage = hostCpuUsage(data.system)
            return usage === null ? [] : [{ x: ts, y: usage }]
        })
        chart.data.datasets[1].label = this.$t('内存使用')
        chart.data.datasets[1].data = this.records.flatMap(({ ts, data }) => {
            const { memoryUsed, memoryTotal } = data.system
            return memoryTotal ? [{ x: ts, y: usagePercent(memoryUsed, memoryTotal) }] : []
        })
        const timeAxis = chart.options.scales?.x
        const windowEnd = this.records[this.records.length - 1]?.ts
        if (timeAxis && windowEnd !== undefined) {
            timeAxis.min = windowEnd - this.range
            timeAxis.max = windowEnd
        }
        chart.update('none')
    }

    handleVisibility() {
        if (!document.hidden) {
            this.load()
        }
    }

    mounted() {
        const options = makeMonitorChartOptions({
            x: {
                type: 'linear',
                border: { display: false },
                grid: { display: false },
                ticks: { maxTicksLimit: 6, color: '#75849b', callback: value => monitorTimeLabel(Number(value)) }
            },
            y: makeMonitorScale('percent', { max: undefined, suggestedMax: 20, ticks: { stepSize: undefined, maxTicksLimit: 5 } })
        }, context => `${context.dataset.label}  ${context.parsed.y?.toFixed(1) ?? '—'}%`)
        options.interaction = { intersect: false, mode: 'nearest', axis: 'x' }
        const cpuFill = ({ chart }: { chart: LineChart }) => {
            const area = chart.chartArea
            if (!area) {
                return hexToRgba(this.cpuColor, 0.12)
            }
            const gradient = chart.ctx.createLinearGradient(0, area.top, 0, area.bottom)
            gradient.addColorStop(0, hexToRgba(this.cpuColor, 0.24))
            gradient.addColorStop(1, hexToRgba(this.cpuColor, 0.015))
            return gradient
        }
        const callbacks = options.plugins?.tooltip?.callbacks
        if (callbacks) {
            callbacks.title = items => items.length ? monitorTimeLabel(items[0].parsed.x ?? 0) : ''
        }
        this.chart = markRaw(new Chart(this.canvas, {
            type: 'line',
            data: {
                datasets: [
                    makeLineDataset<Point>([], this.cpuColor, '', { backgroundColor: cpuFill, tension: 0.22 }),
                    makeLineDataset<Point>([], this.memoryColor, '', { fill: false, tension: 0.22 })
                ]
            },
            options
        }))
        this.load()
        document.addEventListener('visibilitychange', this.handleVisibility)
        this.timer = setInterval(() => {
            if (!document.hidden) {
                this.sample()
            }
        }, POLL_INTERVAL)
    }

    unmounted() {
        this.lifetime.abort()
        this.historyRequest?.abort()
        this.chart?.destroy()
        if (this.timer) {
            clearInterval(this.timer)
        }
        document.removeEventListener('visibilitychange', this.handleVisibility)
    }
}

export default toNative(SystemOverview)
</script>

<template>
  <section class="space-y-4">
    <slot name="summary" :reading="currentReading" :network="currentReading ? networkRates : null" />
    <SystemUpdater :self-container="selfContainer" />
    <div v-if="!$slots.summary" class="card resource-panel">
      <div class="resource-section-header">
        <div class="resource-section-heading max-w-full">
          <div class="row-icon resource-section-icon">
            <i class="fas fa-server"></i>
          </div>
          <div class="min-w-0">
            <div class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
              <h2 class="resource-section-title">{{ $t('当前主机') }}</h2>
              <span class="truncate text-sm text-slate-600" :title="system?.hostName">{{ system?.hostName || '—' }}</span>
            </div>
            <p v-if="system" class="text-xs resource-host-muted truncate mt-0.5">
              {{ system.platform }} <span class="mx-1">·</span> {{ system.kernelArch }}
            </p>
          </div>
        </div>
        <div class="resource-host-status text-xs tabular-nums">
          <span v-if="currentReading === undefined">{{ $t('加载中...') }}</span>
          <span v-else-if="currentReading === null" class="text-amber-700">{{ $t('采样失败') }}</span>
          <template v-else>
            <span class="resource-live-dot size-1.5 shrink-0 rounded-full"></span>
            <span>{{ $t('实时采集') }}</span>
            <time class="resource-host-muted font-mono">{{ sampleTime(currentReading.ts) }}</time>
          </template>
        </div>
      </div>

      <div class="mt-4 grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-3">
        <div v-for="card in statCards" :key="card.label" :class="['stat-card min-w-0', 'resource-metric-' + card.level]">
          <div class="page-icon resource-metric-icon">
            <i :class="['fas', card.icon]"></i>
          </div>
          <div class="min-w-0 flex-1">
            <p class="text-xs font-medium resource-host-muted">{{ $t(card.label) }}</p>
            <p
              class="resource-metric-value mt-1"
              :class="{ 'resource-rate': card.hasRates }"
            >
              <span v-if="card.hasRates" class="resource-rate-arrow">↓</span>
              <span class="truncate">{{ card.value }}<span v-if="card.unit" class="resource-metric-unit">{{ card.unit }}</span></span>
            </p>
            <p
              class="text-xs resource-host-muted mt-1 truncate tabular-nums" :title="card.detail"
              :class="{ 'resource-rate': card.hasRates }"
            >
              <span v-if="card.hasRates" class="resource-rate-arrow">↑</span>
              <span class="truncate">{{ card.detail }}</span>
            </p>
            <div
              class="resource-meter mt-2.5" :class="{ 'resource-meter-split': card.receivedShare !== null }"
              :title="card.receivedShare !== null ? $t('深色为下行占比，浅色为上行占比') : undefined" aria-hidden="true"
            >
              <span :style="{ width: resourceMeterWidth(card.receivedShare ?? card.percent) }"></span>
            </div>
          </div>
        </div>
      </div>
    </div>

    <div class="grid gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(18rem,1fr)]">
      <div class="card resource-panel flex flex-col">
        <div class="resource-section-header shrink-0">
          <div class="resource-section-heading">
            <span class="row-icon resource-section-icon"><i class="fas fa-wave-square"></i></span>
            <h2 class="resource-section-title">{{ $t('资源趋势') }}</h2>
          </div>
          <div class="ml-auto flex w-full flex-wrap items-center justify-between gap-x-4 gap-y-2 sm:w-auto sm:justify-end sm:gap-x-6">
            <div class="flex shrink-0 items-center gap-3 text-xs text-slate-400">
              <span class="monitor-series"><i class="monitor-series-dot" :style="{ backgroundColor: cpuColor }" aria-hidden="true"></i>CPU</span>
              <span class="monitor-series"><i class="monitor-series-dot" :style="{ backgroundColor: memoryColor }" aria-hidden="true"></i>{{ $t('内存') }}</span>
            </div>
            <div class="tab-group ml-auto shrink-0">
              <button
                v-for="item in ranges" :key="item.seconds" type="button"
                :class="['tab-btn', range === item.seconds ? 'tab-btn-active text-primary-600' : 'tab-btn-inactive']"
                :aria-pressed="range === item.seconds"
                @click="switchRange(item.seconds)"
              >
                {{ $t(item.label) }}
              </button>
            </div>
          </div>
        </div>
        <div class="relative h-40 sm:h-[10.75rem] xl:h-auto xl:min-h-[10.75rem] xl:flex-1 mt-3">
          <canvas ref="canvas" class="absolute inset-0" role="img" :aria-label="$t('CPU 和内存使用率趋势')"></canvas>
          <div v-if="records.length < 2" class="absolute inset-0 grid place-items-center bg-white text-sm text-slate-500 text-center">
            {{ $t(historyState === 'loading' ? '加载中...' : historyState === 'failed' ? '获取监控数据失败' : '等待更多采样') }}
          </div>
        </div>
        <p v-if="historyState === 'failed' && records.length >= 2" class="mt-2 text-xs text-amber-700">{{ $t('获取监控数据失败') }}</p>
      </div>

      <div class="card resource-panel">
        <div class="resource-section-header">
          <div class="resource-section-heading">
            <span class="row-icon resource-section-icon"><i class="fas fa-circle-info"></i></span>
            <h2 class="resource-section-title">{{ $t('主机详情') }}</h2>
          </div>
        </div>
        <dl class="mt-2 divide-y divide-slate-100 text-sm">
          <div v-if="version" class="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
            <dt class="text-slate-500">{{ $t('程序版本') }}</dt><dd class="text-right font-medium text-slate-800 break-all">{{ version }}</dd>
          </div>
          <div class="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
            <dt class="text-slate-500">{{ $t('主机名') }}</dt><dd class="text-right font-medium text-slate-800 break-all">{{ system?.hostName || '—' }}</dd>
          </div>
          <div class="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
            <dt class="text-slate-500">{{ $t('操作系统') }}</dt><dd class="text-right font-medium text-slate-800 break-all">{{ system?.platform || '—' }}</dd>
          </div>
          <div class="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
            <dt class="text-slate-500">{{ $t('架构') }}</dt><dd class="text-right font-medium text-slate-800 break-all">{{ system?.kernelArch || '—' }}</dd>
          </div>
          <div class="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
            <dt class="text-slate-500">{{ $t('CPU 核心') }}</dt>
            <dd class="text-right font-medium text-slate-800 tabular-nums">{{ system ? $t('{0} 物理 / {1} 逻辑', system.cpuCore, system.cpuCoreLogic) : '—' }}</dd>
          </div>
          <div class="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
            <dt class="text-slate-500">{{ $t('运行时间') }}</dt><dd class="text-right font-medium text-slate-800 tabular-nums">{{ uptime }}</dd>
          </div>
          <div class="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
            <dt class="text-slate-500">{{ $t('系统时间') }}</dt>
            <dd class="text-right font-medium text-slate-800 tabular-nums break-all">
              <span class="block">{{ latest?.data.time || '—' }}</span>
              <span v-if="latest?.data.timezone" class="block text-xs font-normal text-slate-500">{{ latest.data.timezone }}</span>
            </dd>
          </div>
          <div v-if="latest?.data.gpu?.length" class="grid grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-3 py-1.5">
            <dt class="text-slate-500">GPU</dt><dd class="text-right font-medium text-slate-800">{{ latest.data.gpu.length }}</dd>
          </div>
        </dl>
      </div>
    </div>
  </section>
</template>

<style scoped>
@reference "../../../assets/style.css";

@layer theme, base, components, utilities;

@layer components {
    .resource-host-muted {
        @apply text-slate-500;
    }

    .resource-host-status {
        @apply flex w-fit items-center gap-2 rounded-lg border border-slate-200/70 bg-slate-50 px-2.5 py-1.5 text-slate-600;
    }

    .resource-live-dot {
        @apply bg-emerald-600;
    }

    .resource-metric-icon {
        @apply text-sm;
        color: var(--metric-color, var(--color-primary-600));
        background: color-mix(in srgb, var(--metric-color, var(--color-primary-600)) 10%, transparent);
    }

    .resource-metric-unit {
        @apply ml-1 text-xs font-medium tracking-normal text-slate-500;
    }
}
</style>
