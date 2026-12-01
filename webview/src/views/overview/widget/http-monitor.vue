<script lang="ts">
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import api from '@/service/api'
import type { ApisixMonitorResult, ApisixMonitorValues, CaddyMonitorResult, CaddyMonitorValues, HttpMonitorRecord, HttpMonitorValues } from '@/service/types'

import { makeLineDataset, makeMonitorChartOptions, makeMonitorScale } from '@/helper/chart'
import { POLL_INTERVAL } from '@/helper/format'
import { formatMonitorBytes } from '@/helper/monitor'

import MonitorLineChart from '@/component/monitor-line-chart.vue'

@Component({ components: { MonitorLineChart } })
class HttpMonitor extends Vue {
    @Prop({ type: String, required: true }) readonly source!: 'apisix' | 'caddy'
    @Prop({ type: Number, required: true }) readonly range!: number
    @Ref readonly requestChartRef!: InstanceType<typeof MonitorLineChart>
    @Ref readonly trafficChartRef!: InstanceType<typeof MonitorLineChart>

    metric: 'requests' | 'latency' = 'requests'
    response: Omit<ApisixMonitorResult | CaddyMonitorResult, 'records'> | null = null
    records: HttpMonitorRecord[] = []
    bucketSeconds = 1
    failed = false
    private request: AbortController | null = null
    private timer: ReturnType<typeof setTimeout> | null = null
    private destroyed = false
    private readonly visibilityHandler = () => {
        if (document.hidden) {
            this.stopTimer()
            this.request?.abort()
        } else {
            this.load()
        }
    }

    get loading() {
        return this.request !== null
    }

    get color() {
        return this.source === 'apisix' ? '#ea580c' : '#4f46e5'
    }

    get reading(): ApisixMonitorValues | CaddyMonitorValues {
        return this.response && this.response.interval > 0 && ['ready', 'partial', 'warming'].includes(this.response.state) && !this.response.stale && !this.failed
            ? this.response.latest?.data ?? {} : {}
    }
    get cards() {
        const values = this.reading
        return [
            { label: this.source === 'caddy' ? '代理请求速率' : '请求速率', value: this.number(values.requestsPerSecond), unit: 'req/s', icon: 'fa-arrow-right-arrow-left' },
            { label: '5xx 比例', value: this.number(values.http5xxPercent), unit: '%', icon: 'fa-triangle-exclamation' },
            { label: '平均请求耗时', value: this.number(values.latencyMs), unit: 'ms', icon: 'fa-stopwatch' },
            { label: this.source === 'caddy' ? '在途请求' : '活动连接', value: this.number('inFlightRequests' in values ? values.inFlightRequests : 'activeConnections' in values ? values.activeConnections : undefined, 0), unit: '', icon: 'fa-network-wired' },
        ]
    }
    number(value: number | undefined, digits = 1) {
        return typeof value === 'number' && Number.isFinite(value) ? value.toFixed(digits) : '—'
    }

    async load(history = true) {
        this.stopTimer()
        this.request?.abort()
        const request = new AbortController()
        this.request = request
        try {
            const config = { signal: request.signal, inlineErrors: true, timeout: 10000 }
            const inspect = this.source === 'apisix' ? api.monitorApisixInspect : api.monitorCaddyInspect
            let result
            try {
                result = await inspect(history ? this.range : 0, config)
            } catch (error) {
                if (!history || request.signal.aborted || this.destroyed) {
                    throw error
                }
                history = false
                result = await inspect(0, config)
            }
            const { payload } = result
            if (request.signal.aborted || this.destroyed) {
                return
            }
            if (!payload) {
                this.failed = true
                return
            }
            this.failed = false
            const { records, ...response } = payload
            this.response = response
            if (history) {
                this.bucketSeconds = Math.max(payload.bucketSeconds, 1)
            }
            const points = (history ? records : this.records).filter(record => record.ts >= payload.to - this.range)
            const latest = payload.latest
            const tail = points[points.length - 1]
            if (latest && latest.ts >= payload.to - this.range && (!tail || latest.ts >= tail.ts)) {
                if (tail && Math.floor(tail.ts / this.bucketSeconds) === Math.floor(latest.ts / this.bucketSeconds)) {
                    points[points.length - 1] = latest
                } else {
                    points.push(latest)
                }
            }
            this.records = points
            this.draw()
        } catch {
            if (!request.signal.aborted && !this.destroyed) {
                this.failed = true
            }
        } finally {
            if (this.request === request) {
                this.request = null
                this.schedule()
            }
        }
    }

    @Watch('range')
    onRangeChange() {
        this.load()
    }

    selectMetric(metric: 'requests' | 'latency') {
        this.metric = metric
        this.draw()
    }

    draw() {
        this.$nextTick(() => {
            if (this.destroyed) {
                return
            }
            const points: (HttpMonitorRecord | null)[] = []
            let previous: HttpMonitorRecord | null = null
            const gap = Math.max((this.response?.interval ?? 0) * 3, this.bucketSeconds * 2, 60)
            for (const record of this.records) {
                if (previous && (record.epoch !== previous.epoch || record.ts - previous.ts > gap)) {
                    points.push(null)
                }
                points.push(record)
                previous = record
            }
            const labels = points.map(record => record ? new Date(record.ts * 1000).toLocaleTimeString() : '')
            const values = (key: keyof HttpMonitorValues) => points.map(record => record?.data[key] ?? null)
            const latency = this.metric === 'latency'
            const primary = latency ? 'latencyMs' : 'requestsPerSecond'
            const requestDatasets = [makeLineDataset(values(primary), this.color, this.$t(latency ? '平均请求耗时' : '请求速率'), { spanGaps: false })]
            if (latency) {
                requestDatasets.push(makeLineDataset(values('p95LatencyMs'), '#f59e0b', this.$t('P95 请求耗时'), { spanGaps: false, fill: false }))
            }
            this.requestChartRef?.flush({ labels, datasets: requestDatasets }, makeMonitorChartOptions({ y: makeMonitorScale('count') }, ctx =>
                `${ctx.dataset.label}: ${this.number(Number(ctx.parsed.y))} ${latency ? 'ms' : 'req/s'}`
            ))
            this.trafficChartRef?.flush({ labels, datasets: [
                makeLineDataset(values('ingressBytesPerSecond'), '#10b981', this.$t('请求流量'), { spanGaps: false }),
                makeLineDataset(values('egressBytesPerSecond'), this.color, this.$t('响应流量'), { spanGaps: false, fill: false }),
            ] }, makeMonitorChartOptions({ y: makeMonitorScale('rate') }, ctx => `${ctx.dataset.label}: ${formatMonitorBytes(Number(ctx.parsed.y), true)}`))
        })
    }

    schedule() {
        this.stopTimer()
        if (this.destroyed || document.hidden) {
            return
        }
        const inactive = this.response && (!this.response.configured || this.response.interval <= 0)
        const delay = inactive ? 60_000 : Math.max((this.response?.interval ?? 15) * 1000, POLL_INTERVAL)
        const history = this.failed || !this.response || this.response.storageState !== 'ready' || !!inactive
        this.timer = setTimeout(() => this.load(history), delay)
    }

    stopTimer() {
        if (this.timer !== null) {
            clearTimeout(this.timer)
            this.timer = null
        }
    }

    mounted() {
        document.addEventListener('visibilitychange', this.visibilityHandler)
        if (!document.hidden) {
            this.load()
        }
    }

    beforeUnmount() {
        this.destroyed = true
        this.stopTimer()
        this.request?.abort()
        document.removeEventListener('visibilitychange', this.visibilityHandler)
    }
}

export default toNative(HttpMonitor)
</script>

<template>
  <div class="space-y-4" :aria-busy="loading">
    <div class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 gap-3">
      <div v-for="card in cards" :key="card.label" class="stat-card min-w-0">
        <div class="page-icon resource-service-icon"><i :class="['fas', card.icon]" aria-hidden="true"></i></div>
        <div class="min-w-0 flex-1">
          <p class="resource-service-label">{{ $t(card.label) }}</p>
          <p class="resource-service-value font-mono">{{ card.value }} <span v-if="card.value !== '—'" class="text-xs font-normal text-slate-400">{{ card.unit }}</span></p>
        </div>
      </div>
    </div>
    <div class="grid grid-cols-1 xl:grid-cols-2 gap-4">
      <section class="metric-card min-w-0">
        <div class="monitor-card-header">
          <h3 class="text-sm font-medium text-slate-600">{{ $t(metric === 'latency' ? '请求耗时趋势' : '请求速率趋势') }}</h3>
          <div class="tab-group ml-auto">
            <button type="button" :class="['tab-btn-text', metric === 'requests' ? 'tab-btn-active' : 'tab-btn-inactive']" :aria-pressed="metric === 'requests'" @click="selectMetric('requests')">{{ $t('请求速率') }}</button>
            <button type="button" :class="['tab-btn-text', metric === 'latency' ? 'tab-btn-active' : 'tab-btn-inactive']" :aria-pressed="metric === 'latency'" @click="selectMetric('latency')">{{ $t('请求耗时') }}</button>
          </div>
        </div>
        <MonitorLineChart ref="requestChartRef" :chart-key="source + '-requests'" />
        <div class="monitor-card-legend">
          <span class="monitor-series"><i class="monitor-series-dot" :style="{ backgroundColor: color }"></i>{{ $t(metric === 'latency' ? '平均请求耗时' : '请求速率') }}</span>
          <span v-if="metric === 'latency'" class="monitor-series"><i class="monitor-series-dot bg-amber-500"></i>{{ $t('P95 请求耗时') }}</span>
        </div>
      </section>
      <section class="metric-card min-w-0">
        <div class="monitor-card-header">
          <h3 class="text-sm font-medium text-slate-600">{{ $t('HTTP 流量趋势') }}</h3>
          <span class="ml-auto text-xs text-slate-400 font-mono">B/s</span>
        </div>
        <MonitorLineChart ref="trafficChartRef" :chart-key="source + '-traffic'" />
        <div class="monitor-card-legend">
          <span class="monitor-series"><i class="monitor-series-dot bg-emerald-500"></i>{{ $t('请求流量') }}</span>
          <span class="monitor-series"><i class="monitor-series-dot" :style="{ backgroundColor: color }"></i>{{ $t('响应流量') }}</span>
        </div>
      </section>
    </div>
    <p v-if="source === 'apisix' && 'healthyUpstreams' in reading && 'unhealthyUpstreams' in reading" class="text-xs text-slate-500">
      {{ $t('健康上游') }} {{ number(reading.healthyUpstreams, 0) }} / {{ $t('异常上游') }} {{ number(reading.unhealthyUpstreams, 0) }}
    </p>
    <p v-if="response?.storageState === 'failed'" class="text-xs text-amber-600" role="status">{{ $t('监控历史存储异常，实时采样仍可用；请检查数据目录与磁盘空间。') }}</p>
    <p v-if="response?.state === 'disabled'" class="text-xs text-slate-500">{{ $t('请在系统配置中设置监控采集间隔；查询不会自动开启网关指标。') }}</p>
  </div>
</template>
