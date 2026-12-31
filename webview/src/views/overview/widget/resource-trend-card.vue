<script lang="ts">
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import { makeLineDataset, makeMonitorChartOptions, makeMonitorScale } from '@/helper/chart'
import { formatMonitorBytes, monitorTimeLabel } from '@/helper/monitor'

import MonitorLineChart from '@/component/monitor-line-chart.vue'

@Component({ components: { MonitorLineChart } })
class ResourceTrendCard extends Vue {
    @Prop({ required: true }) readonly name!: string
    @Prop({ required: true }) readonly rank!: number
    @Prop({ required: true }) readonly range!: number
    @Prop({ required: true }) readonly end!: number
    @Prop({ required: true }) readonly points!: { ts: number; cpu?: number | null; memory?: number | null }[]
    @Prop({ default: '' }) readonly path!: string
    @Prop({ default: false }) readonly totals!: boolean
    @Prop({ default: false }) readonly loading!: boolean
    @Ref readonly chartRef!: InstanceType<typeof MonitorLineChart>

    readonly cpuColor = '#0284c7'
    readonly memoryColor = '#7c3aed'

    // 绘制 CPU 和内存趋势，孤立的采样点以圆点显示。
    @Watch('range')
    @Watch('points')
    draw() {
        const from = this.end - this.range
        const points = this.points.filter(point => point.ts >= from && point.ts <= this.end).sort((a, b) => a.ts - b.ts)
        const options = makeMonitorChartOptions({
            x: {
                type: 'linear', min: from, max: this.end, border: { display: false }, grid: { display: false },
                ticks: { font: { size: 9 }, color: '#75849b', maxTicksLimit: 4, callback: value => monitorTimeLabel(Number(value)) },
            },
            y: this.totals ? makeMonitorScale('count') : makeMonitorScale('percent', { max: undefined, suggestedMax: 20, ticks: { stepSize: undefined, maxTicksLimit: 5 } }),
            ...(this.totals ? { memory: makeMonitorScale('bytes', { position: 'right', grid: { drawOnChartArea: false } }) } : {}),
        }, item => {
            const value = item.parsed.y ?? 0
            const detail = this.totals
                ? item.dataset.yAxisID === 'memory' ? formatMonitorBytes(value) : `${value.toFixed(2)} vCPU`
                : `${value.toFixed(1)}%`
            return `${item.dataset.label}  ${detail}`
        })
        options.interaction = { intersect: false, mode: 'nearest', axis: 'x' }
        const callbacks = options.plugins?.tooltip?.callbacks
        if (callbacks) {
            callbacks.title = items => items.length ? monitorTimeLabel(items[0].parsed.x ?? this.end) : ''
        }
        const line = (metric: 'cpu' | 'memory', color: string, label: string) => {
            const data = points.flatMap(({ ts, [metric]: y }) => y === undefined ? [] : [{ x: ts, y }])
            const maxGap = Math.max(120, Math.ceil(this.range / (this.totals ? 120 : 300)) * 2)
            const radius = data.map(({ x, y }, index) => {
                if (y === null) {
                    return 0
                }
                const before = data[index - 1]
                const after = data[index + 1]
                return (before && before.y !== null && x - before.x <= maxGap) ||
                    (after && after.y !== null && after.x - x <= maxGap) ? 0 : 2
            })
            return makeLineDataset(data, color, label, {
                yAxisID: this.totals && metric === 'memory' ? 'memory' : 'y',
                order: metric === 'cpu' ? 1 : 0,
                fill: metric === 'cpu', tension: 0.22, pointRadius: radius, spanGaps: maxGap,
            })
        }
        this.$nextTick(() => this.chartRef?.flush({
            datasets: [line('cpu', this.cpuColor, 'CPU'), line('memory', this.memoryColor, this.$t('内存'))],
        }, options))
    }

    mounted() {
        this.draw()
    }
}

export default toNative(ResourceTrendCard)
</script>

<template>
  <article class="metric-card min-w-0 h-full space-y-3" :aria-label="name" :aria-busy="loading">
    <div class="title-group justify-between">
      <h3 class="item-title-sm min-w-0" :title="name">
        <span class="mr-1 font-semibold tabular-nums">TOP{{ rank }}:</span>
        <RouterLink v-if="path" :to="path" class="hover:text-primary-600">{{ name }}</RouterLink>
        <span v-else>{{ name }}</span>
      </h3>
      <div class="flex shrink-0 items-center gap-2 text-xs text-slate-600">
        <span class="inline-flex items-center gap-1"><i class="monitor-series-dot" :style="{ '--series-color': cpuColor }" aria-hidden="true"></i>{{ totals ? 'CPU (vCPU)' : 'CPU' }}</span>
        <span class="inline-flex items-center gap-1"><i class="monitor-series-dot" :style="{ '--series-color': memoryColor }" aria-hidden="true"></i>{{ $t('内存') }}</span>
      </div>
    </div>
    <MonitorLineChart ref="chartRef" class="h-40" :chart-key="name" :label="$t(totals ? '资源趋势' : 'CPU 和内存使用率趋势')" />
    <slot />
  </article>
</template>
