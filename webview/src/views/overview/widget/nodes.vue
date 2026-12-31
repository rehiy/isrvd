<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { MonitorHostRecord, NodeInfo } from '@/service/types'

import { POLL_INTERVAL } from '@/helper/format'
import { hostCpuUsage, monitorCapacity, resourceMeterWidth, usageLevel } from '@/helper/monitor'
import { nodePath, nodeStatus } from '@/helper/node'

interface NodeMetric {
    label: string
    percent: number | null
    detail: string
    value?: string
    receivedShare?: number | null
    hasRates?: boolean
}

@Component
class NodeResources extends Vue {
    portal = usePortal()

    @Prop({ default: undefined }) readonly currentReading?: MonitorHostRecord | null
    @Prop({ default: null }) readonly network!: { received: string; sent: string; receivedShare: number | null } | null

    resourceMeterWidth = resourceMeterWidth

    nodeStatus = nodeStatus
    readings = new Map<string, MonitorHostRecord | null>()
    private request: AbortController | null = null
    private timer: ReturnType<typeof setInterval> | null = null

    // 返回中控和已激活节点，当前节点排在首位。
    get nodes() {
        const system = this.reading('')?.data.system
        const nodes = [
            {
                id: '', name: this.$t('中控'), online: true, status: 'active',
                hostname: system?.hostName, os: system?.platform, arch: system?.kernelArch
            },
            ...this.portal.nodes.filter(node => node.status === 'active')
        ]
        const id = this.portal.currentNodeId
        const current = this.currentReading?.data.system
        const selected = nodes.find(node => node.id === id) ?? {
            id, name: this.$t('节点'), online: !!current, status: 'active',
            hostname: current?.hostName, os: current?.platform, arch: current?.kernelArch
        }
        return [selected, ...nodes.filter(node => node.id !== id)]
    }

    // 在线节点数
    get onlineCount() {
        return this.nodes.filter(node => node.online).length
    }

    // 节点的最新用量
    reading(id: string) {
        return id === this.portal.currentNodeId ? this.currentReading : this.readings.get(id)
    }

    // 节点概览页地址
    nodeOverviewPath(id: string) {
        return nodePath(id) + '#/overview'
    }

    // 返回节点的资源指标，仅当前节点包含磁盘和网络。
    metricValues(node: Pick<NodeInfo, 'id' | 'online'>) {
        const selected = node.id === this.portal.currentNodeId
        const system = node.online || selected ? this.reading(node.id)?.data.system : undefined
        const metrics: NodeMetric[] = [
            {
                label: 'CPU', percent: hostCpuUsage(system),
                detail: system ? this.$t('{0} 物理 / {1} 逻辑', system.cpuCore, system.cpuCoreLogic) : ''
            },
            { label: '内存', ...monitorCapacity(system?.memoryUsed, system?.memoryTotal) }
        ]
        if (selected) {
            const disk = monitorCapacity(system?.diskUsed, system?.diskTotal)
            const { network } = this
            metrics.push(
                { label: '磁盘', ...disk, detail: disk.detail || (system ? this.$t('暂无磁盘数据') : '') },
                {
                    label: '网络速率', percent: null, receivedShare: network?.receivedShare ?? null,
                    value: network?.received, detail: network?.sent ?? '', hasRates: !!network
                }
            )
        }
        return metrics.map(metric => ({
            ...metric,
            value: metric.value ?? (metric.percent === null ? '—' : metric.percent.toFixed(1) + '%'),
            level: usageLevel(metric.percent)
        }))
    }

    // 刷新节点列表，并以有限并发采集其他在线节点的指标。
    async load() {
        if (this.request) {
            return
        }
        const request = new AbortController()
        this.request = request
        try {
            await this.portal.nodeLoad(true)
            if (request.signal.aborted || this.portal.nodesLoadFailed) {
                return
            }
            const online = this.nodes.slice(1).filter(node => node.online)
            const onlineIDs = new Set(online.map(node => node.id))
            for (const id of this.readings.keys()) {
                if (!onlineIDs.has(id)) {
                    this.readings.delete(id)
                }
            }
            const concurrency = 4
            for (let start = 0; start < online.length && !request.signal.aborted; start += concurrency) {
                await Promise.all(online.slice(start, start + concurrency).map(node => this.loadSample(node.id, request.signal)))
            }
        } finally {
            this.request = null
        }
    }

    // 加载单个节点的用量
    async loadSample(id: string, signal: AbortSignal) {
        let record: MonitorHostRecord | null
        try {
            const { payload } = await api.nodeHostInspect(id, signal)
            record = payload?.data?.system ? payload : null
        } catch {
            record = null
        }
        if (!signal.aborted) {
            this.readings.set(id, record)
        }
    }

    // 页面恢复显示后刷新
    handleVisibilityChange() {
        if (!document.hidden) {
            this.load()
        }
    }

    mounted() {
        this.load()
        document.addEventListener('visibilitychange', this.handleVisibilityChange)
        this.timer = setInterval(this.handleVisibilityChange, POLL_INTERVAL * 3)
    }

    unmounted() {
        this.request?.abort()
        if (this.timer) {
            clearInterval(this.timer)
        }
        document.removeEventListener('visibilitychange', this.handleVisibilityChange)
    }
}

export default toNative(NodeResources)
</script>

<template>
  <section class="card resource-panel">
    <div class="resource-section-header">
      <div class="resource-section-heading">
        <span class="row-icon resource-section-icon"><i class="fas fa-sitemap"></i></span>
        <h2 class="resource-section-title">{{ $t('节点资源') }}</h2>
      </div>
      <span class="badge-sm badge-muted tabular-nums">{{ $t('{0} / {1} 在线', onlineCount, nodes.length) }}</span>
    </div>
    <p v-if="portal.nodesLoadFailed" class="mt-3 text-sm text-amber-700">{{ $t('加载失败，请刷新重试') }}</p>
    <p v-else-if="portal.nodesLoading" class="mt-3 text-sm text-slate-500">{{ $t('加载中...') }}</p>
    <div class="mt-3 overview-stat-grid">
      <article
        v-for="(node, index) in nodes" :key="node.id"
        class="resource-node"
        :aria-current="index === 0 ? 'true' : undefined"
        :class="index !== 0 && node.online && 'transition-colors hover:border-primary-300 focus-within:ring-2 focus-within:ring-primary-500'"
      >
        <div class="flex items-center gap-2.5">
          <span class="row-icon bg-white text-primary-600"><i :class="['fas text-xs', node.id ? 'fa-server' : 'fa-sitemap']"></i></span>
          <div class="min-w-0 flex-1">
            <a
              v-if="index !== 0 && node.online"
              :href="nodeOverviewPath(node.id)" :title="node.name"
              class="item-title-sm font-semibold hover:text-primary-600 after:absolute after:inset-0"
            >
              {{ node.name }}
            </a>
            <span v-else class="item-title-sm font-semibold" :title="node.name">{{ node.name }}</span>
            <p v-if="node.hostname || node.os || node.arch" class="title-subtitle-truncate">{{ [node.hostname, node.os, node.arch].filter(Boolean).join(' · ') }}</p>
          </div>
          <span v-if="index === 0" class="badge-sm badge-primary shrink-0">{{ $t('当前节点') }}</span>
          <span v-else :class="['inline-flex items-center gap-1.5 shrink-0 text-xs', nodeStatus(node).cls]">
            <span class="size-1.5 rounded-full bg-current"></span>{{ $t(nodeStatus(node).text) }}
          </span>
        </div>
        <dl class="resource-node-metrics">
          <div v-for="metric in metricValues(node)" :key="metric.label" class="min-w-0" :title="metric.detail">
            <dt class="text-xs text-slate-500">{{ $t(metric.label) }}</dt>
            <dd class="mt-0.5 text-base font-semibold tabular-nums text-slate-900" :class="{ 'resource-rate': metric.hasRates }">
              <span v-if="metric.hasRates" class="resource-rate-arrow">↓</span>
              <span class="truncate">{{ metric.value }}</span>
            </dd>
            <dd
              v-if="index === 0 || metric.detail" class="min-h-4 truncate text-xs text-slate-500 tabular-nums"
              :class="{ 'resource-rate': metric.hasRates }"
            >
              <span v-if="metric.hasRates" class="resource-rate-arrow">↑</span>
              <span class="truncate">{{ metric.detail }}</span>
            </dd>
            <div
              v-if="index === 0 || metric.percent !== null"
              :class="['resource-meter mt-1.5', 'resource-metric-' + metric.level, { 'resource-meter-split': metric.receivedShare != null }]"
              :title="metric.receivedShare != null ? $t('深色为下行占比，浅色为上行占比') : undefined" aria-hidden="true"
            >
              <span :style="{ '--meter-width': resourceMeterWidth(metric.receivedShare ?? metric.percent) }"></span>
            </div>
          </div>
        </dl>
        <p v-if="(index === 0 || node.online) && reading(node.id) === null" class="mt-2 text-xs text-amber-700">{{ $t('获取监控数据失败') }}</p>
      </article>
    </div>
  </section>
</template>
