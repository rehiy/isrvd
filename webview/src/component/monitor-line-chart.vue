<script lang="ts">
import type { ChartData, ChartOptions } from 'chart.js'
import { markRaw } from 'vue'
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import Chart from '@/helper/chart'

type MonitorLinePoint = number | { x: number; y: number | null } | null

@Component
class MonitorLineChart extends Vue {
    @Prop({ type: String, required: true }) readonly chartKey!: string
    @Prop({ type: String, default: '' }) readonly label!: string
    @Ref readonly canvasRef!: HTMLCanvasElement

    private chart: Chart<'line', MonitorLinePoint[], string> | null = null
    waiting = true

    // 更新或创建图表；复制数据后再交给 Chart.js，避免与响应式数据互相影响。
    flush(data: ChartData<'line', MonitorLinePoint[], string>, options: ChartOptions<'line'>) {
        if (!this.canvasRef?.isConnected) {
            return
        }
        const snapshot = {
            labels: [...(data.labels ?? [])],
            datasets: data.datasets.map(dataset => ({ ...dataset, data: [...dataset.data] })),
        }
        if (this.chart) {
            this.chart.data = snapshot
            this.chart.options = options
            this.chart.update('none')
        } else {
            this.chart = markRaw(new Chart(this.canvasRef, { type: 'line', data: snapshot, options }))
        }
        this.waiting = !snapshot.labels.length && !snapshot.datasets.some(dataset =>
            dataset.data.some(point => typeof point === 'number' || (point !== null && point.y !== null))
        )
    }

    // 销毁图表并恢复等待状态
    clear() {
        this.chart?.destroy()
        this.chart = null
        this.waiting = true
    }

    beforeUnmount() {
        this.clear()
    }
}

export default toNative(MonitorLineChart)
</script>

<template>
  <div class="monitor-chart-box">
    <canvas ref="canvasRef" class="w-full h-full" :role="label ? 'img' : undefined" :aria-label="label || undefined"></canvas>
    <div v-if="waiting" class="absolute inset-0 flex items-center justify-center">
      <span class="text-xs text-slate-300">{{ $t('等待数据...') }}</span>
    </div>
  </div>
</template>
