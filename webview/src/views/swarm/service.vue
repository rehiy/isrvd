<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { SwarmServiceDetail, SwarmTask } from '@/service/types'

import { formatTime } from '@/helper/format'

import DetailToolbar from '@/component/detail-toolbar.vue'
import PageState from '@/component/page-state.vue'
import ResourceTabs from '@/component/resource-tabs.vue'

@Component({
    components: { DetailToolbar, PageState, ResourceTabs }
})
class ServiceInfo extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    serviceData: SwarmServiceDetail | null = null
    formatTime = formatTime
    tasks: SwarmTask[] = []
    loading = false

    // ─── 计算属性 ───
    // 当前路由中的服务 ID
    get serviceId() {
        return this.$route.params.id as string
    }

    // 返回服务更新状态的文案和颜色。
    get updateStatus() {
        const state = this.serviceData?.updateState
        switch (state) {
            case 'updating':
                return { text: this.$t('更新中'), tone: 'text-amber-600 font-medium' }
            case 'paused':
                return { text: this.$t('已暂停'), tone: 'text-amber-600 font-medium' }
            case 'completed':
                return { text: this.$t('更新完成'), tone: 'text-emerald-600 font-medium' }
            case 'rollback_started':
                return { text: this.$t('回滚中'), tone: 'text-amber-600 font-medium' }
            case 'rollback_paused':
                return { text: this.$t('回滚已暂停'), tone: 'text-amber-600 font-medium' }
            case 'rollback_completed':
                return { text: this.$t('回滚完成'), tone: 'text-emerald-600 font-medium' }
            default:
                return state ? { text: state, tone: 'text-slate-500' } : null
        }
    }

    // 统计任务在各节点的分布，按运行数降序。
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

    // ─── 方法 ───
    // 加载服务详情和任务；刷新时任务读取失败则保留原有数据。
    async loadDetail() {
        if (this.loading) {
            return
        }
        const serviceId = this.serviceId
        this.loading = true
        try {
            const [detail, tasks] = await Promise.allSettled([
                api.swarmServiceInspect(serviceId),
                this.portal.hasPerm('GET /api/swarm/tasks') ? api.swarmTaskList(serviceId) : undefined,
            ])
            if (serviceId !== this.serviceId || detail.status === 'rejected') {
                return
            }
            if (tasks.status === 'rejected' && this.serviceData) {
                return
            }
            this.serviceData = detail.value.payload ?? null
            this.tasks = tasks.status === 'fulfilled' ? tasks.value?.payload ?? [] : []
        } finally {
            this.loading = false
        }
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadDetail()
    }
}

export default toNative(ServiceInfo)
</script>

<template>
  <div class="page">
    <DetailToolbar
      icon="fa-cubes" icon-class="bg-emerald-500"
      :title="serviceData?.name || $t('服务详情')" :subtitle="serviceId"
      :loading="loading" :refresh="loadDetail"
    >
      <template #tabs>
        <ResourceTabs resource="service" :resource-id="serviceId" />
      </template>
    </DetailToolbar>

    <!-- Loading -->
    <PageState v-if="loading" loading />

    <!-- 未找到 -->
    <PageState v-else-if="!serviceData" icon="fa-cubes" :title="$t('未找到服务详情')" />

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
            <div v-if="updateStatus" class="col-span-2">
              <label class="form-label">{{ $t('更新状态') }}</label>
              <div class="detail-value" :class="updateStatus.tone">{{ updateStatus.text }}</div>
              <p v-if="serviceData.updateMessage" class="text-xs text-slate-500">{{ serviceData.updateMessage }}</p>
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
