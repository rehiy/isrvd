<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { SwarmNodeDetail, SwarmServiceInfo } from '@/service/types'

import { formatFileSize, formatTime } from '@/helper/format'

import DetailToolbar from '@/component/detail-toolbar.vue'
import PageState from '@/component/page-state.vue'

@Component({
    components: { DetailToolbar, PageState }
})
class NodeDetail extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    nodeData: SwarmNodeDetail | null = null
    loading = false
    services: SwarmServiceInfo[] = []
    servicesError = false
    formatFileSize = formatFileSize
    formatTime = formatTime

    // ─── 计算属性 ───
    // 当前路由中的节点 ID
    get nodeId() {
        return this.$route.params.id as string
    }

    // 按名称排序的标签
    get labelRows() {
        return Object.entries(this.nodeData?.labels || {}).sort(([a], [b]) => a.localeCompare(b))
    }

    // ─── 方法 ───
    // 加载节点与其服务，互不影响
    async loadDetail() {
        if (this.loading) {
            return
        }
        this.loading = true
        try {
            await Promise.allSettled([this.loadNode(), this.loadServices()])
        } finally {
            this.loading = false
        }
    }

    // 加载节点详情
    async loadNode() {
        this.nodeData = null
        const res = await api.swarmNodeInspect(this.nodeId)
        this.nodeData = res.payload ?? null
    }

    // 加载节点上的服务
    async loadServices() {
        this.services = []
        this.servicesError = false
        if (!this.portal.hasPerm('GET /api/swarm/node/:id/services')) {
            return
        }
        try {
            const res = await api.swarmNodeServiceList(this.nodeId)
            this.services = res.payload ?? []
        } catch {
            this.servicesError = true
        }
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadDetail()
    }
}

export default toNative(NodeDetail)
</script>

<template>
  <div class="page">
    <DetailToolbar
      icon="fa-server" icon-class="bg-blue-500"
      :title="$t('节点详情')" :subtitle="nodeId"
      :loading="loading" :refresh="loadDetail"
    />

    <!-- Loading -->
    <PageState v-if="loading" loading />

    <!-- Detail -->
    <div v-else-if="nodeData" class="card-body space-y-4 text-sm">
      <!-- 基本信息 -->
      <div>
        <h2 class="section-title">{{ $t('基本信息') }}</h2>
        <div class="grid grid-cols-2 gap-3">
          <div class="col-span-2">
            <label class="form-label">{{ $t('节点 ID') }}</label>
            <code class="detail-value-mono">{{ nodeData.id }}</code>
          </div>
          <div>
            <label class="form-label">{{ $t('主机名') }}</label>
            <div class="detail-value flex items-center gap-2">
              {{ nodeData.hostname }}
              <span v-if="nodeData.leader" class="text-xs text-indigo-600"><i class="fas fa-crown mr-1"></i>Leader</span>
            </div>
          </div>
          <div>
            <label class="form-label">{{ $t('地址') }}</label>
            <div class="detail-value">{{ nodeData.addr || '-' }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('角色') }}</label>
            <div class="detail-value capitalize">{{ nodeData.role }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('状态') }}</label>
            <div class="detail-value capitalize">{{ nodeData.state }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('可用性') }}</label>
            <div class="detail-value capitalize">{{ nodeData.availability }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('引擎版本') }}</label>
            <div class="detail-value">{{ nodeData.engineVersion || '-' }}</div>
          </div>
        </div>
      </div>

      <!-- Labels -->
      <div>
        <h2 class="section-title" :class="{ 'section-title-table': labelRows.length > 0 }">{{ $t('节点标签') }}</h2>
        <p v-if="labelRows.length === 0" class="empty-note">{{ $t('暂无节点标签') }}</p>
        <div v-else class="panel-frame border-t-0 rounded-t-none">
          <table class="w-full table-fixed">
            <thead>
              <tr class="data-table-heading">
                <th class="th-sm">{{ $t('标签键') }}</th>
                <th class="th-sm">{{ $t('标签值') }}</th>
              </tr>
            </thead>
            <tbody class="data-table-body">
              <tr v-for="([key, value]) in labelRows" :key="key" class="data-table-row">
                <td class="px-3 py-2 font-mono text-xs text-blue-600 break-all">{{ key }}</td>
                <td class="px-3 py-2 font-mono text-xs text-slate-600 break-all" :class="{ 'text-slate-400': !value }">{{ value || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- 硬件资源 -->
      <div>
        <h2 class="section-title">{{ $t('硬件资源') }}</h2>
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="form-label">{{ $t('操作系统') }}</label>
            <div class="detail-value capitalize">{{ nodeData.os || '-' }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('架构') }}</label>
            <div class="detail-value">{{ nodeData.architecture || '-' }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('CPU 核数') }}</label>
            <div class="detail-value">{{ nodeData.cpus || '-' }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('内存') }}</label>
            <div class="detail-value">{{ nodeData.memoryBytes ? formatFileSize(nodeData.memoryBytes) : '-' }}</div>
          </div>
        </div>
      </div>

      <div v-if="portal.hasPerm('GET /api/swarm/node/:id/services')">
        <h2 class="section-title">{{ $t('运行中的服务（{0}）', services.length) }}</h2>
        <p class="text-xs text-slate-500 mb-3">{{ $t('运行副本仅统计当前节点。') }}</p>
        <p v-if="servicesError" class="empty-note">{{ $t('加载失败，请刷新重试') }}</p>
        <p v-else-if="services.length === 0" class="empty-note">{{ $t('当前节点暂无运行中的服务') }}</p>
        <template v-else>
          <div class="card-table card-table-desktop">
            <table class="w-full">
              <thead>
                <tr class="data-table-heading">
                  <th class="th">{{ $t('服务') }}</th>
                  <th class="th">{{ $t('模式') }}</th>
                  <th class="th">{{ $t('本节点运行副本') }}</th>
                </tr>
              </thead>
              <tbody class="data-table-body">
                <tr v-for="svc in services" :key="svc.id" class="data-table-row">
                  <td class="td-resource">
                    <router-link v-if="portal.hasPerm('GET /api/swarm/service/:id')" :to="{ name: 'swarm-service', params: { id: svc.id } }" class="item-title hover:text-emerald-600">{{ svc.name }}</router-link>
                    <span v-else class="item-title">{{ svc.name }}</span>
                    <code class="item-subtitle-mono">{{ svc.image }}</code>
                  </td>
                  <td class="td-text capitalize">{{ svc.mode }}</td>
                  <td class="td-text">{{ svc.runningTasks }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="card-list-mobile">
            <div v-for="svc in services" :key="svc.id" class="card-interactive">
              <div class="card-info-row">
                <div class="list-icon bg-emerald-400"><i class="fas fa-cubes text-white text-base"></i></div>
                <div class="min-w-0">
                  <router-link v-if="portal.hasPerm('GET /api/swarm/service/:id')" :to="{ name: 'swarm-service', params: { id: svc.id } }" class="item-title-sm hover:text-emerald-600">{{ svc.name }}</router-link>
                  <span v-else class="item-title-sm">{{ svc.name }}</span>
                  <code class="item-subtitle-mono">{{ svc.image }}</code>
                </div>
              </div>
              <div class="card-prop-row">
                <span class="text-xs text-slate-400">{{ $t('模式') }}</span>
                <span class="text-xs text-slate-500 capitalize">{{ svc.mode }}</span>
              </div>
              <div class="card-prop-row">
                <span class="text-xs text-slate-400">{{ $t('本节点运行副本') }}</span>
                <span class="text-xs text-slate-500">{{ svc.runningTasks }}</span>
              </div>
            </div>
          </div>
        </template>
      </div>

      <!-- 时间信息 -->
      <div>
        <h2 class="section-title">{{ $t('时间信息') }}</h2>
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="form-label">{{ $t('创建时间') }}</label>
            <div class="detail-value">{{ formatTime(nodeData.createdAt) }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('更新时间') }}</label>
            <div class="detail-value">{{ formatTime(nodeData.updatedAt) }}</div>
          </div>
        </div>
      </div>
    </div>

    <!-- Empty -->
    <PageState v-else icon="fa-server" :title="$t('未找到节点详情')" />
  </div>
</template>
