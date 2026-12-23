<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { MonitorHostRecord } from '@/service/types'

import { POLL_INTERVAL } from '@/helper/format'

import SystemCpuMem from './monitor/cpu_mem.vue'
import SystemDisk from './monitor/disk.vue'
import SystemGo from './monitor/go.vue'
import SystemGpu from './monitor/gpu.vue'
import SystemNetwork from './monitor/network.vue'

@Component({
    components: { SystemCpuMem, SystemGpu, SystemDisk, SystemNetwork, SystemGo }
})
class MonitorPage extends Vue {
    portal = usePortal()

    loading = true
    ready = false

    // ─── 时间区间选择 ───
    timeRanges = [
        { label: '5分钟', value: 300 },
        { label: '1小时', value: 3600 },
        { label: '6小时', value: 21600 },
        { label: '12小时', value: 43200 },
        { label: '24小时', value: 86400 }
    ]
    selectedRange = 300  // 默认5分钟

    private pollTimer: ReturnType<typeof setInterval> | null = null
    private request: AbortController | null = null
    private lastDispatchedTs = 0

    // ─── Refs ───
    @Ref readonly cpuMemRef!: InstanceType<typeof SystemCpuMem>
    @Ref readonly gpuRef!: InstanceType<typeof SystemGpu>
    @Ref readonly diskRef!: InstanceType<typeof SystemDisk>
    @Ref readonly networkRef!: InstanceType<typeof SystemNetwork>
    @Ref readonly goRef!: InstanceType<typeof SystemGo>

    // ─── 方法 ───
    private dispatchData(rec: MonitorHostRecord): boolean {
        const { ts, data } = rec
        if (!data || ts <= this.lastDispatchedTs) {
            return false
        }
        this.lastDispatchedTs = ts
        // 只更新数据，不更新图表
        this.cpuMemRef?.pushData(data, ts)
        this.gpuRef?.pushData(data, ts)
        this.diskRef?.pushData(data, ts)
        this.networkRef?.pushData(data, ts)
        this.goRef?.pushData(data, ts)
        return true
    }

    private updateCharts() {
        // 显式调用各组件的图表更新方法
        this.cpuMemRef?.flushCharts()
        this.gpuRef?.flushCharts()
        this.diskRef?.flushCharts()
        this.networkRef?.flushCharts()
        this.goRef?.flushCharts()
    }

    private async fetchRealtime(signal: AbortSignal): Promise<boolean> {
        const res = await api.monitorHostInspect({ since: 0 }, signal)
        return !signal.aborted && !!res.payload && this.dispatchData(res.payload)
    }

    private async loadHistory(signal: AbortSignal) {
        try {
            const res = await api.monitorHostInspect({ since: this.selectedRange }, signal)
            if (!signal.aborted && Array.isArray(res.payload)) {
                for (const record of res.payload) {
                    this.dispatchData(record)
                }
            }
        } catch {
            // 历史请求失败时仍尝试读取实时数据。
        }
    }

    clearAllData() {
        this.lastDispatchedTs = 0
        this.cpuMemRef?.clearData()
        this.gpuRef?.clearData()
        this.diskRef?.clearData()
        this.networkRef?.clearData()
        this.goRef?.clearData()
    }

    async switchTimeRange(range: number) {
        if (this.selectedRange === range) {
            return
        }
        this.selectedRange = range
        await this.refresh(true)
    }

    private async poll() {
        if (!this.portal.username || document.hidden) {
            this.stopRequests()
            return
        }
        if (this.request) {
            return
        }
        const request = new AbortController()
        this.request = request
        try {
            if (await this.fetchRealtime(request.signal)) {
                this.ready = true
                this.updateCharts()
            }
        } catch {
            // 实时请求失败时等待下一轮。
        } finally {
            if (!request.signal.aborted) {
                this.request = null
            }
        }
    }

    handleVisibilityChange() {
        if (document.hidden) {
            this.stopRequests()
        } else if (this.selectedRange === 300 || this.loading) {
            void this.refresh(false)
        }
    }

    private stopRequests() {
        this.request?.abort()
        this.request = null
        if (this.pollTimer) {
            clearInterval(this.pollTimer)
            this.pollTimer = null
        }
    }

    private async refresh(reset: boolean) {
        this.stopRequests()
        if (reset) {
            this.clearAllData()
            this.ready = false
        }
        this.loading = !this.ready
        if (document.hidden) {
            return
        }
        const request = new AbortController()
        this.request = request
        await this.loadHistory(request.signal)
        if (request.signal.aborted) {
            return
        }
        try {
            await this.fetchRealtime(request.signal)
        } catch {
            // 实时请求失败时保留已加载的数据。
        }
        if (request.signal.aborted) {
            return
        }
        this.request = null
        this.ready = this.lastDispatchedTs > 0
        this.loading = false
        if (this.ready) {
            this.updateCharts()
        }
        if (this.selectedRange === 300) {
            this.pollTimer = setInterval(() => this.poll(), POLL_INTERVAL)
        }
    }

    // ─── 生命周期 ───
    mounted() {
        // 组件挂载后开始监听页面可见性变化并加载数据
        document.addEventListener('visibilitychange', this.handleVisibilityChange)
        void this.refresh(true)
    }

    unmounted() {
        // 组件销毁时清理定时器和事件监听
        this.stopRequests()
        document.removeEventListener('visibilitychange', this.handleVisibilityChange)
    }
}

export default toNative(MonitorPage)
</script>

<template>
  <div class="page">
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-blue-600">
            <i class="fas fa-desktop text-white text-sm"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('系统监控') }}</h1>
            <p class="title-subtitle">{{ $t('实时系统资源监控') }}</p>
          </div>
        </div>
        <div class="flex items-center gap-3">
          <div class="tab-group">
            <button
              v-for="range in timeRanges"
              :key="range.value"
              type="button"
              :class="['tab-btn', selectedRange === range.value ? 'tab-btn-active text-blue-600' : 'tab-btn-inactive']"
              :aria-pressed="selectedRange === range.value"
              @click="switchTimeRange(range.value)"
            >
              {{ $t(range.label) }}
            </button>
          </div>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-blue-600">
            <i class="fas fa-desktop text-white text-sm"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('系统监控') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('实时系统资源监控') }}</p>
          </div>
        </div>
      </div>
      <!-- 移动端 Tab -->
      <div class="tab-group md:hidden mt-3 overflow-x-auto">
        <button
          v-for="range in timeRanges"
          :key="range.value"
          type="button"
          :class="['tab-btn flex-1 whitespace-nowrap', selectedRange === range.value ? 'tab-btn-active text-blue-600' : 'tab-btn-inactive']"
          :aria-pressed="selectedRange === range.value"
          @click="switchTimeRange(range.value)"
        >
          {{ $t(range.label) }}
        </button>
      </div>
    </div>

    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <div v-else-if="!ready" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-triangle-exclamation text-3xl text-slate-300"></i>
        </div>
        <p class="empty-state-title">{{ $t('获取系统信息失败') }}</p>
        <p class="empty-state-description">{{ $t('请检查服务状态后刷新重试') }}</p>
      </div>
    </div>

    <!-- 图表组件用 v-show 保持挂载，避免切换时销毁重建 -->
    <div v-show="!loading && ready" class="card-body space-y-4">
      <SystemCpuMem ref="cpuMemRef" :range-seconds="selectedRange" />
      <SystemGpu ref="gpuRef" :range-seconds="selectedRange" />
      <SystemDisk ref="diskRef" :range-seconds="selectedRange" />
      <SystemNetwork ref="networkRef" :range-seconds="selectedRange" />
      <SystemGo ref="goRef" :range-seconds="selectedRange" />
    </div>
  </div>
</template>
