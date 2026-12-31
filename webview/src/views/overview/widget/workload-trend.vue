<script lang="ts">
import { Component, Prop, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { containerResourceValues, usagePercent } from '@/helper/monitor'

import ResourceTrendCard from './resource-trend-card.vue'

interface ContainerSample extends ReturnType<typeof containerResourceValues> {
    ts: number
}

interface RankedContainer extends ContainerSample {
    historyID: string
    name: string
    path?: string
}

// 将容器样本换算为占总量的百分比，数据缺失时为空
function trendPoint({ ts, cpuPercent, cpuCores, memoryUsage, memoryLimit }: ContainerSample) {
    return {
        ts,
        cpu: cpuPercent !== null && cpuCores ? cpuPercent / cpuCores : null,
        memory: memoryUsage !== null && memoryLimit ? usagePercent(memoryUsage, memoryLimit) : null,
    }
}

@Component({ components: { ResourceTrendCard } })
class WorkloadTrend extends Vue {
    @Prop({ required: true }) readonly container!: RankedContainer
    @Prop({ required: true }) readonly rank!: number
    @Prop({ required: true }) readonly range!: number
    loading = false
    failed = false
    private samples = new Map<number, ReturnType<typeof trendPoint>>()
    private request: AbortController | null = null

    // 按时间排列的样本
    get points() {
        return [...this.samples.values()]
    }

    // 加载容器历史并与已有的实时采样合并。
    @Watch('range')
    async load() {
        if (!usePortal().hasPerm('GET /api/monitor/container')) {
            return
        }
        this.request?.abort()
        const request = new AbortController()
        this.request = request
        this.failed = false
        this.loading = true
        try {
            const { payload } = await api.monitorContainerHistory({ id: this.container.historyID, since: this.range }, {
                signal: request.signal, timeout: 10_000, inlineErrors: true,
            })
            if (!request.signal.aborted) {
                for (const record of payload ?? []) {
                    if (!this.samples.has(record.ts)) {
                        this.samples.set(record.ts, trendPoint({ ts: record.ts, ...containerResourceValues(record) }))
                    }
                }
            }
        } catch {
            if (!request.signal.aborted) {
                this.failed = true
            }
        } finally {
            if (!request.signal.aborted) {
                this.loading = false
                this.updateSample()
            }
        }
    }

    // 追加最新样本
    @Watch('container')
    updateSample() {
        const latest = trendPoint(this.container)
        const previous = this.samples.get(latest.ts)
        if (!previous || previous.cpu !== latest.cpu || previous.memory !== latest.memory) {
            this.samples.set(latest.ts, latest)
        }
        const cutoff = latest.ts - this.range
        for (const ts of this.samples.keys()) {
            if (ts < cutoff) {
                this.samples.delete(ts)
            }
        }
    }

    mounted() {
        this.updateSample()
        this.load()
    }

    beforeUnmount() {
        this.request?.abort()
    }
}

export default toNative(WorkloadTrend)
</script>

<template>
  <ResourceTrendCard :name="container.name" :rank="rank" :range="range" :end="container.ts" :points="points" :path="container.path" :loading="loading">
    <p v-if="failed" class="text-xs text-amber-700" role="status">{{ $t('获取监控数据失败') }}</p>
  </ResourceTrendCard>
</template>
