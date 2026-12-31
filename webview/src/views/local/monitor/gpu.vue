<script lang="ts">
import type { ChartOptions } from 'chart.js'
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import type { SystemStat, SystemGPU } from '@/service/types'

import { makeLineDataset, makeMonitorChartOptions, makeMonitorScale } from '@/helper/chart'
import { appendMonitorPoint, usagePercent, semanticColor } from '@/helper/monitor'

import MonitorLineChart from '@/component/monitor-line-chart.vue'

interface GpuHistory {
    ts: number[]
    labels: string[]
    util: number[]
    vram: number[]
    power: (number | null)[]
}

@Component({ components: { MonitorLineChart } })
class SystemGpu extends Vue {
    @Prop({ type: Number, default: 300 }) readonly rangeSeconds!: number

    @Ref readonly chartRefs!: InstanceType<typeof MonitorLineChart>[]

    gpuHistories: Record<string, GpuHistory> = {}
    currentGpus: SystemGPU[] = []

    memPercent = usagePercent

    semanticColor = semanticColor

    // 温度对应的颜色
    gpuTempColor(temp: number): string {
        if (temp < 0) {
            return 'text-slate-400'
        }
        if (temp >= 80) {
            return 'text-red-500'
        }
        if (temp >= 60) {
            return 'text-amber-500'
        }
        return 'text-emerald-500'
    }

    // GPU 的稳定标识
    gpuKey(gpu: SystemGPU): string {
        return gpu.deviceKey || `gpu-${gpu.index}`
    }

    // 返回 GPU 图表选项，左轴为使用率，右轴为功率。
    gpuChartOptions(): ChartOptions<'line'> {
        return makeMonitorChartOptions(
            {
                y: makeMonitorScale('percent', { position: 'left' }),
                y1: makeMonitorScale('power', {
                    position: 'right', grid: { drawOnChartArea: false }, ticks: { color: '#f59e0b' }
                })
            },
            ctx => {
                const value = (ctx.parsed.y ?? 0).toFixed(1)
                const unit = ctx.dataset.yAxisID === 'y1' ? ' W' : '%'
                return (ctx.dataset.label ?? '') + ': ' + value + unit
            }
        )
    }

    // 将各 GPU 的历史数据同步到图表。
    flushCharts() {
        this.$nextTick(() => {
            for (const chart of this.chartRefs ?? []) {
                const h = this.gpuHistories[chart.chartKey] ?? { labels: [], util: [], vram: [], power: [] }
                chart.flush({
                    labels: h.labels,
                    datasets: [
                        makeLineDataset(h.util, '#10b981', this.$t('使用率')),
                        makeLineDataset(h.vram, '#8b5cf6', this.$t('显存')),
                        makeLineDataset(h.power, '#f59e0b', this.$t('功耗'), { yAxisID: 'y1', fill: false }),
                    ],
                }, this.gpuChartOptions())
            }
        })
    }

    // 清空数据与图表
    clearData() {
        for (const chart of this.chartRefs ?? []) {
            chart.clear()
        }
        this.currentGpus = []
        this.gpuHistories = {}
    }

    // 记录 GPU 采样，并清理已移除的 GPU。
    pushData(payload: SystemStat, ts: number) {
        this.currentGpus = payload.gpu || []
        const active = new Set(this.currentGpus.map(gpu => this.gpuKey(gpu)))
        for (const key of Object.keys(this.gpuHistories)) {
            if (!active.has(key)) {
                delete this.gpuHistories[key]
            }
        }
        if (!payload.gpu?.length) {
            return
        }

        payload.gpu.forEach(gpu => {
            const key = this.gpuKey(gpu)

            if (!this.gpuHistories[key]) {
                this.gpuHistories[key] = { ts: [], labels: [], util: [], vram: [], power: [] }
            }
            const h = this.gpuHistories[key]

            appendMonitorPoint(
                h,
                ts,
                this.rangeSeconds,
                () => {
                    h.util.push(gpu.utilization)
                    h.vram.push(this.memPercent(gpu.memoryUsed, gpu.memoryTotal))
                    h.power.push(gpu.powerUsage >= 0 ? gpu.powerUsage : null)
                },
                count => {
                    h.util.splice(0, count)
                    h.vram.splice(0, count)
                    h.power.splice(0, count)
                }
            )
        })
    }

    unmounted() {
        this.clearData()
    }
}

export default toNative(SystemGpu)
</script>

<template>
  <div v-if="currentGpus?.length" class="grid grid-cols-1 gap-4 md:grid-cols-2">
    <div v-for="gpu in currentGpus" :key="gpuKey(gpu)" class="metric-card min-w-0">
      <div class="absolute inset-x-0 top-0 h-0.5 bg-gradient-to-r from-emerald-400 to-transparent"></div>
      <div class="monitor-card-header">
        <div class="monitor-card-heading">
          <div class="monitor-card-icon">
            <i class="fas fa-microchip text-sm"></i>
          </div>
          <div class="min-w-0 flex-1">
            <p class="monitor-card-title">{{ $t('显卡') }}<template v-if="currentGpus.length > 1"> {{ gpu.index }}</template></p>
            <p class="truncate text-xs text-slate-400" :title="gpu.name">{{ gpu.name }}</p>
          </div>
        </div>
        <div class="monitor-card-metrics">
          <span class="monitor-headline">{{ $t('使用率') }}
            <span :class="['monitor-card-value', semanticColor(gpu.utilization)]">{{ gpu.utilization.toFixed(1) }}%</span>
          </span>
        </div>
      </div>
      <MonitorLineChart ref="chartRefs" :chart-key="gpuKey(gpu)" />
      <div class="monitor-card-legend">
        <span class="monitor-series"><span class="monitor-series-dot bg-emerald-500"></span>{{ $t('使用率') }}</span>
        <span v-if="gpu.memoryTotal > 0" class="monitor-series">
          <span class="monitor-series-dot bg-violet-500"></span>{{ $t('显存') }}
          <span class="text-slate-600 tabular-nums">{{ memPercent(gpu.memoryUsed, gpu.memoryTotal) }}%</span>
        </span>
        <span v-if="gpu.powerUsage >= 0" class="monitor-series">
          <span class="monitor-series-dot bg-amber-500"></span>{{ $t('功耗') }}
          <span class="text-slate-600 tabular-nums">{{ gpu.powerUsage.toFixed(1) }} W</span>
        </span>
        <span v-if="gpu.temperature >= 0" :class="['inline-flex shrink-0 items-center gap-1 whitespace-nowrap', gpuTempColor(gpu.temperature)]">
          <i class="fas fa-temperature-half"></i>{{ gpu.temperature }}°C
        </span>
        <span v-if="gpu.fanSpeed >= 0" class="inline-flex shrink-0 items-center gap-1 whitespace-nowrap">
          <i class="fas fa-fan"></i>{{ gpu.fanSpeed }}%
        </span>
      </div>
    </div>
  </div>
</template>
