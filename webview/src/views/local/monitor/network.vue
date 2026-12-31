<script lang="ts">
import type { ChartOptions } from 'chart.js'
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import type { SystemStat, SystemNetInterface } from '@/service/types'

import { makeLineDataset, makeMonitorChartOptions, makeMonitorScale } from '@/helper/chart'
import { appendMonitorPoint, formatMonitorBytes } from '@/helper/monitor'

import MonitorLineChart from '@/component/monitor-line-chart.vue'

interface TimeSeriesHistory {
    ts: number[]
    labels: string[]
    recv: (number | null)[]
    sent: (number | null)[]
}

// 按数字大小排序名称，如 eth2 在 eth10 之前
const NATURAL_COLLATOR = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

@Component({ components: { MonitorLineChart } })
class SystemNetwork extends Vue {
    @Prop({ type: Number, default: 300 }) readonly rangeSeconds!: number

    @Ref readonly chartRefs!: InstanceType<typeof MonitorLineChart>[]

    netHistory: Record<string, TimeSeriesHistory> = {}
    private lastNetIO: Record<string, { recv: number; sent: number; time: number }> = {}
    currentIfaces: SystemNetInterface[] = []
    formatMonitorBytes = formatMonitorBytes

    // 排除虚拟网卡
    physicalInterfaces(list: SystemNetInterface[]) {
        if (!list) {
            return []
        }
        const virtualPrefixes = ['lo', 'docker', 'veth', 'br-', 'overlay', 'flannel', 'cni', 'tunl', 'dummy', 'virbr']
        return list
            .filter(ni => !virtualPrefixes.some(p => ni.name.startsWith(p)))
            .sort((a, b) => NATURAL_COLLATOR.compare(a.name, b.name))
    }

    // 最近一次的收发速率
    currentRate(name: string, dir: 'recv' | 'sent'): number | null {
        const values = this.netHistory[name]?.[dir]
        return values?.length ? values[values.length - 1] : null
    }

    // 收发速率之和
    totalRate(name: string): number | null {
        const recv = this.currentRate(name, 'recv')
        const sent = this.currentRate(name, 'sent')
        return recv === null || sent === null ? null : recv + sent
    }

    // 流量图表配置
    netChartOptions(): ChartOptions<'line'> {
        return makeMonitorChartOptions(
            { y: makeMonitorScale('rate') },
            ctx => (ctx.dataset.label ?? '') + ': ' + formatMonitorBytes(ctx.parsed.y ?? 0, true)
        )
    }

    // 更新图表
    flushCharts() {
        this.$nextTick(() => {
            for (const chart of this.chartRefs ?? []) {
                const h = this.netHistory[chart.chartKey] ?? { labels: [], recv: [], sent: [] }
                chart.flush({
                    labels: h.labels,
                    datasets: [makeLineDataset(h.recv, '#10b981', this.$t('下行')), makeLineDataset(h.sent, '#3b82f6', this.$t('上行'))],
                }, this.netChartOptions())
            }
        })
    }

    // 清空数据与图表
    clearData() {
        for (const chart of this.chartRefs ?? []) {
            chart.clear()
        }
        this.currentIfaces = []
        this.netHistory = {}
        this.lastNetIO = {}
    }

    // 记录物理网卡采样并换算收发速率，计数器回退时该点留空。
    pushData(payload: SystemStat, ts: number) {
        const ifaces = payload.system?.netInterface || []
        const physicalIfaces = this.physicalInterfaces(ifaces)
        this.currentIfaces = physicalIfaces
        const active = new Set(physicalIfaces.map(ni => ni.name))
        for (const name of Object.keys(this.netHistory)) {
            if (!active.has(name)) {
                delete this.netHistory[name]
                delete this.lastNetIO[name]
            }
        }
        if (!ifaces.length) {
            return
        }

        const nowTime = ts * 1000

        physicalIfaces.forEach((ni) => {
            const name = ni.name
            const last = this.lastNetIO[name]

            let recvRate: number | null = null
            let sentRate: number | null = null
            if (!Number.isFinite(nowTime) || nowTime <= 0 || (last && nowTime <= last.time)) {
                return
            }
            if (last) {
                const dt = (nowTime - last.time) / 1000
                if (ni.bytesRecv >= last.recv && ni.bytesSent >= last.sent) {
                    recvRate = (ni.bytesRecv - last.recv) / dt
                    sentRate = (ni.bytesSent - last.sent) / dt
                }
            }

            this.lastNetIO[name] = { recv: ni.bytesRecv, sent: ni.bytesSent, time: nowTime }

            if (!this.netHistory[name]) {
                this.netHistory[name] = { ts: [], labels: [], recv: [], sent: [] }
            }
            const h = this.netHistory[name]

            appendMonitorPoint(
                h,
                ts,
                this.rangeSeconds,
                () => {
                    h.recv.push(recvRate)
                    h.sent.push(sentRate)
                },
                (count) => {
                    h.recv.splice(0, count)
                    h.sent.splice(0, count)
                }
            )
        })
    }

    unmounted() {
        this.clearData()
    }
}

export default toNative(SystemNetwork)
</script>

<template>
  <div v-if="currentIfaces.length" class="space-y-3">
    <div class="grid grid-cols-1 gap-4">
      <div v-for="ni in currentIfaces" :key="ni.name" class="metric-card min-w-0">
        <div class="absolute inset-x-0 top-0 h-0.5 bg-gradient-to-r from-cyan-400 to-transparent"></div>
        <div class="monitor-card-header">
          <div class="monitor-card-heading">
            <div class="monitor-card-icon">
              <i class="fas fa-network-wired text-sm"></i>
            </div>
            <div class="min-w-0 flex-1">
              <p class="monitor-card-title" :title="`${$t('网络')} - ${ni.name}`">{{ $t('网络') }} - {{ ni.name }}</p>
            </div>
          </div>
          <div class="monitor-card-metrics">
            <span class="monitor-headline">{{ $t('吞吐') }} <span class="monitor-card-value text-slate-700">{{ totalRate(ni.name) === null ? '—' : formatMonitorBytes(totalRate(ni.name) ?? 0, true) }}</span></span>
          </div>
        </div>
        <MonitorLineChart ref="chartRefs" :chart-key="ni.name" />
        <div class="monitor-card-legend">
          <span class="monitor-series">
            <span class="monitor-series-dot bg-emerald-500"></span>{{ $t('下行') }}
            <span class="tabular-nums text-slate-600">{{ currentRate(ni.name, 'recv') === null ? '—' : formatMonitorBytes(currentRate(ni.name, 'recv') ?? 0, true) }}</span>
            <span class="whitespace-nowrap">· {{ $t('累计收') }} <span class="tabular-nums">{{ formatMonitorBytes(ni.bytesRecv) }}</span></span>
          </span>
          <span class="monitor-series">
            <span class="monitor-series-dot bg-blue-500"></span>{{ $t('上行') }}
            <span class="tabular-nums text-slate-600">{{ currentRate(ni.name, 'sent') === null ? '—' : formatMonitorBytes(currentRate(ni.name, 'sent') ?? 0, true) }}</span>
            <span class="whitespace-nowrap">· {{ $t('累计发') }} <span class="tabular-nums">{{ formatMonitorBytes(ni.bytesSent) }}</span></span>
          </span>
        </div>
      </div>
    </div>
  </div>
</template>
