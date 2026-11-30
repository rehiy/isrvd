<script lang="ts">
import type { ChartData, ChartOptions } from 'chart.js'
import { markRaw } from 'vue'
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import Chart from '@/helper/chart'

@Component
class MonitorLineChart extends Vue {
    @Prop({ type: String, required: true }) readonly chartKey!: string
    @Ref readonly canvasRef!: HTMLCanvasElement

    private chart: Chart<'line', (number | null)[], string> | null = null
    waiting = true

    flush(data: ChartData<'line', (number | null)[], string>, options: ChartOptions<'line'>) {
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
        this.waiting = !snapshot.labels.length
    }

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
    <canvas ref="canvasRef" class="w-full h-full"></canvas>
    <div v-if="waiting" class="absolute inset-0 flex items-center justify-center">
      <span class="text-xs text-slate-300">{{ $t('等待数据...') }}</span>
    </div>
  </div>
</template>
