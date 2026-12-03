<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal, useSwarmDeploymentStore } from '@/stores'

import api from '@/service/api'
import type { SwarmServiceDetail, SwarmTask } from '@/service/types'

import { formatTime } from '@/helper/format'

@Component
class ServiceInfo extends Vue {
    portal = usePortal()
    deployment = useSwarmDeploymentStore()

    // ─── 数据属性 ───
    serviceData: SwarmServiceDetail | null = null
    formatTime = formatTime
    tasks: SwarmTask[] = []
    loading = false
    private stopDeployment?: () => void
    private detailGeneration = 0

    get serviceId() {
        return (this.$route.params.id as string | undefined) || ''
    }

    get canReadDeployment() {
        return this.portal.hasPerm('GET /api/swarm/service/:id')
    }

    get releaseStatus() {
        return this.canReadDeployment ? this.deployment.statusFor(this.serviceId) : undefined
    }

    @Watch('canReadDeployment')
    observeDeployment() {
        this.stopDeployment?.()
        this.stopDeployment = this.serviceId && this.canReadDeployment ? this.deployment.observe(this.serviceId) : undefined
    }

    @Watch('serviceId')
    onServiceChange() {
        this.observeDeployment()
        this.serviceData = null
        this.tasks = []
        if (this.serviceId && this.$route.name === 'swarm-service') void this.loadDetail()
    }

    refresh() {
        void this.deployment.refresh(true)
        void this.loadDetail()
    }

    // ─── 方法 ───
    activeTab() {
        return this.$route.name
    }

    switchTab(name: string) {
        this.$router.push({ name, params: { id: this.serviceId } })
    }

    get nodeDistribution() {
        const map = new Map<string, { nodeID: string; nodeName: string; running: number; total: number }>()
        for (const t of this.tasks) {
            const key = t.nodeID || t.nodeName
            if (!map.has(key)) {
                map.set(key, { nodeID: t.nodeID, nodeName: t.nodeName || t.nodeID, running: 0, total: 0 })
            }
            const entry = map.get(key)
            if (!entry) {
                continue
            }
            entry.total++
            if (t.state === 'running') {
                entry.running++
            }
        }
        return [...map.values()].sort((a, b) => b.running - a.running)
    }

    async loadDetail() {
        const id = this.serviceId
        if (!id) return
        const generation = ++this.detailGeneration
        this.loading = true
        try {
            const [detailRes, tasksRes] = await Promise.all([
                api.swarmServiceInspect(id),
                this.portal.hasPerm('GET /api/swarm/tasks') ? api.swarmTaskList(id) : undefined,
            ])
            if (generation !== this.detailGeneration || id !== this.serviceId) return
            this.serviceData = detailRes.payload ?? null
            this.tasks = tasksRes?.payload ?? []
        } finally {
            if (generation === this.detailGeneration) this.loading = false
        }
    }

    // ─── 生命周期 ───
    mounted() {
        this.observeDeployment()
        void this.loadDetail()
    }

    beforeUnmount() {
        this.detailGeneration++
        this.stopDeployment?.()
    }
}

export default toNative(ServiceInfo)
</script>

<template>
  <div class="page">
    <!-- Toolbar -->
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-emerald-500">
            <i class="fas fa-cubes text-white"></i>
          </div>
          <div>
            <h1 class="text-lg font-semibold text-slate-800">{{ serviceData?.name || $t('服务详情') }}</h1>
            <p class="text-xs text-slate-600 font-mono truncate max-w-xs">{{ serviceId }}</p>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <div class="tab-group">
            <button v-if="portal.hasPerm('GET /api/swarm/service/:id')" :class="['tab-btn', activeTab() === 'swarm-service' ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="switchTab('swarm-service')">
              <i class="fas fa-circle-info"></i><span>{{ $t('详情') }}</span>
            </button>
            <button v-if="portal.hasPerm('GET /api/swarm/service/:id/logs')" :class="['tab-btn', activeTab() === 'swarm-service-logs' ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="switchTab('swarm-service-logs')">
              <i class="fas fa-file-lines"></i><span>{{ $t('日志') }}</span>
            </button>
          </div>
          <button class="btn btn-secondary" @click="refresh">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="block md:hidden">
        <div class="flex items-center justify-between mb-3">
          <div class="title-group">
            <div class="page-icon bg-emerald-500">
              <i class="fas fa-cubes text-white"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ serviceData?.name || $t('服务详情') }}</h1>
              <p class="text-xs text-slate-600 font-mono truncate">{{ serviceId.slice(0, 12) }}</p>
            </div>
          </div>
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="refresh">
            <i class="fas fa-rotate text-sm"></i>
          </button>
        </div>
        <div class="tab-group justify-center">
          <button v-if="portal.hasPerm('GET /api/swarm/service/:id')" :class="['tab-btn', activeTab() === 'swarm-service' ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="switchTab('swarm-service')">
            <i class="fas fa-circle-info"></i><span>{{ $t('详情') }}</span>
          </button>
          <button v-if="portal.hasPerm('GET /api/swarm/service/:id/logs')" :class="['tab-btn', activeTab() === 'swarm-service-logs' ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="switchTab('swarm-service-logs')">
            <i class="fas fa-file-lines"></i><span>{{ $t('日志') }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- Loading -->
    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <!-- 未找到 -->
    <div v-else-if="!serviceData" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-cubes text-4xl text-slate-300"></i>
        </div>
        <p class="text-slate-600 font-medium">{{ $t('未找到服务详情') }}</p>
      </div>
    </div>

    <!-- 内容 -->
    <div v-else class="card-body space-y-4 text-sm">
      <!-- 基本信息 -->
      <div>
        <h2 class="section-title">{{ $t('基本信息') }}</h2>
        <div class="space-y-3">
          <div>
            <label class="form-label">{{ $t('服务 ID') }}</label>
            <code class="detail-value-mono">{{ serviceData.id }}</code>
          </div>
          <div>
            <label class="form-label">{{ $t('镜像') }}</label>
            <code class="detail-value-mono">{{ serviceData.image }}</code>
          </div>
          <div class="grid grid-cols-2 gap-3">
            <div>
              <label class="form-label">{{ $t('模式') }}</label>
              <div class="detail-value capitalize">{{ serviceData.mode }}</div>
            </div>
            <div>
              <label class="form-label">{{ $t('副本') }}</label>
              <div class="detail-value">
                <span class="text-emerald-600 font-medium">{{ serviceData.runningTasks }}</span>
                <span v-if="serviceData.mode === 'replicated'" class="text-slate-400"> / {{ serviceData.replicas ?? '?' }}</span>
                <span v-else class="text-slate-400"> {{ $t('运行中') }}</span>
              </div>
            </div>
            <div>
              <label class="form-label">{{ $t('创建时间') }}</label>
              <div class="detail-value">{{ formatTime(serviceData.createdAt) }}</div>
            </div>
            <div>
              <label class="form-label">{{ $t('更新时间') }}</label>
              <div class="detail-value">{{ formatTime(serviceData.updatedAt) }}</div>
            </div>
            <div v-if="releaseStatus || serviceData.updateState" class="col-span-2">
              <label class="form-label">{{ $t('更新状态') }}</label>
              <template v-if="releaseStatus">
                <div class="detail-value flex flex-wrap items-center justify-between gap-2">
                  <div class="flex flex-wrap items-center gap-x-3 gap-y-1" aria-live="polite">
                    <span :class="deployment.tone(releaseStatus.state)">{{ deployment.label(releaseStatus.state) }}</span>
                    <span v-if="releaseStatus.state !== 'submitted' && releaseStatus.state !== 'unknown'" class="text-xs text-slate-500">{{ $t('运行任务 {0}/{1}', releaseStatus.running, releaseStatus.desired) }}</span>
                    <span v-if="deployment.reason(releaseStatus)" class="text-xs text-slate-500">{{ deployment.reason(releaseStatus) }}</span>
                  </div>
                  <button v-if="releaseStatus.state === 'failed' && portal.hasPerm('GET /api/swarm/service/:id/logs')" type="button" class="btn btn-secondary" @click="switchTab('swarm-service-logs')">
                    <i class="fas fa-file-lines"></i>{{ $t('查看日志') }}
                  </button>
                </div>
                <p class="form-help">{{ $t('结果依据 Swarm 调度状态，不代表应用健康检查通过') }}</p>
                <p v-if="deployment.stopped" class="form-help">{{ $t('已停止自动刷新，可手动查询最新结果') }}</p>
              </template>
              <template v-else>
                <div class="detail-value">{{ serviceData.updateState }}</div>
                <p v-if="serviceData.updateMessage" class="text-xs text-slate-500">{{ serviceData.updateMessage }}</p>
              </template>
            </div>
          </div>
        </div>
      </div>

      <!-- 网络 -->
      <div v-if="serviceData.networks && serviceData.networks.length > 0">
        <h2 class="section-title">{{ $t('网络') }}</h2>
        <div class="flex flex-wrap gap-1.5">
          <span v-for="n in serviceData.networks" :key="n" class="badge-sm bg-blue-50 text-blue-700">{{ n }}</span>
        </div>
      </div>

      <!-- 端口 -->
      <div v-if="serviceData.ports && serviceData.ports.length > 0">
        <h2 class="section-title">{{ $t('端口映射') }}</h2>
        <div class="space-y-2">
          <div v-for="(p, idx) in serviceData.ports" :key="idx" class="detail-value flex items-center gap-2">
            <code class="text-xs font-mono text-emerald-700 font-medium">{{ p.publishedPort }}</code>
            <i class="fas fa-arrow-right text-slate-300 text-xs"></i>
            <code class="text-xs font-mono text-slate-600">{{ p.targetPort }}/{{ p.protocol }}</code>
            <span class="ml-auto text-xs text-slate-400 capitalize">{{ p.publishMode }}</span>
          </div>
        </div>
      </div>

      <!-- 挂载 -->
      <div v-if="serviceData.mounts && serviceData.mounts.length > 0">
        <h2 class="section-title">{{ $t('挂载') }}</h2>
        <div class="space-y-2">
          <div v-for="(mt, idx) in serviceData.mounts" :key="idx" class="detail-value text-xs font-mono flex items-center gap-2 flex-wrap">
            <span class="text-slate-400 capitalize">{{ mt.type }}</span>
            <code class="text-slate-700">{{ mt.source || $t('(匿名)') }}</code>
            <i class="fas fa-arrow-right text-slate-300"></i>
            <code class="text-slate-700">{{ mt.target }}</code>
            <span v-if="mt.readOnly" class="ml-auto text-amber-600">{{ $t('只读') }}</span>
          </div>
        </div>
      </div>

      <!-- 环境变量 -->
      <div v-if="serviceData.env && serviceData.env.length > 0">
        <h2 class="section-title">{{ $t('环境变量') }}</h2>
        <div class="space-y-2">
          <code v-for="(env, idx) in serviceData.env" :key="idx" class="detail-value-mono">{{ env }}</code>
        </div>
      </div>

      <!-- 启动参数 -->
      <div v-if="serviceData.args && serviceData.args.length > 0">
        <h2 class="section-title">{{ $t('启动参数') }}</h2>
        <code class="detail-value-mono">{{ serviceData.args.join(' ') }}</code>
      </div>

      <!-- 约束 -->
      <div v-if="serviceData.constraints && serviceData.constraints.length > 0">
        <h2 class="section-title">{{ $t('调度约束') }}</h2>
        <div class="space-y-2">
          <code v-for="(c, idx) in serviceData.constraints" :key="idx" class="detail-value-mono">{{ c }}</code>
        </div>
      </div>

      <!-- 节点分布 -->
      <div v-if="nodeDistribution.length > 0 && portal.hasPerm('GET /api/swarm/node/:id')">
        <h2 class="section-title">{{ $t('节点分布') }}</h2>
        <div class="space-y-2">
          <div v-for="node in nodeDistribution" :key="node.nodeName" class="detail-value flex items-center gap-2 cursor-pointer hover:bg-slate-100 transition-colors" @click="$router.push({ name: 'swarm-node', params: { id: node.nodeID } })">
            <i class="fas fa-server text-slate-400 text-xs w-3"></i>
            <span class="text-xs font-mono text-slate-700 flex-1 truncate">{{ node.nodeName }}</span>
            <span class="text-xs">
              <span class="text-emerald-600 font-medium">{{ node.running }}</span>
              <span class="text-slate-400"> /  {{ node.total }} {{ $t('任务') }}</span>
            </span>
            <span class="text-xs text-slate-500">{{ node.running > 0 ? $t('运行中') : $t('空闲') }}</span>
          </div>
        </div>
      </div>

      <!-- Labels -->
      <div v-if="serviceData.labels && Object.keys(serviceData.labels).length > 0">
        <h2 class="section-title">Labels</h2>
        <div class="space-y-2">
          <div v-for="(val, key) in serviceData.labels" :key="key" class="detail-value-mono">
            <span class="text-blue-600">{{ key }}</span><span class="text-slate-400 mx-1">=</span><span class="text-slate-600">{{ val }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
