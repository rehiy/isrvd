<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import api from '@/service/api'
import type { DockerNetworkDetail } from '@/service/types'

import DetailToolbar from '@/component/detail-toolbar.vue'
import PageState from '@/component/page-state.vue'

@Component({
    components: { DetailToolbar, PageState }
})
class NetworkDetail extends Vue {

    // ─── 数据属性 ───
    detailData: DockerNetworkDetail | null = null
    loading = false

    // 当前路由中的网络 ID
    get networkId() {
        return this.$route.params.id as string
    }

    // 加载网络详情
    async loadDetail() {
        this.loading = true
        try {
            const res = await api.dockerNetworkInspect(this.networkId)
            this.detailData = res.payload ?? null
        } finally {
            this.loading = false
        }
    }
    // ─── 生命周期 ───
    mounted() {
        this.loadDetail()
    }
}

export default toNative(NetworkDetail)
</script>

<template>
  <div class="page">
    <DetailToolbar
      icon="fa-network-wired" icon-class="bg-purple-500"
      :title="$t('网络详情')" :subtitle="detailData?.name || networkId"
      :loading="loading" :refresh="loadDetail"
    />

    <!-- Loading -->
    <PageState v-if="loading" loading />

    <!-- Detail Content -->
    <div v-else-if="detailData" class="card-body space-y-4 text-sm">
      <!-- 基本信息 -->
      <div>
        <h2 class="section-title">{{ $t('基本信息') }}</h2>
        <div class="grid grid-cols-2 gap-3">
          <div class="col-span-2">
            <label class="form-label">{{ $t('名称') }}</label>
            <div class="detail-value">{{ detailData.name }}</div>
          </div>
          <div class="col-span-2">
            <label class="form-label">ID</label>
            <code class="detail-value-mono">{{ detailData.id }}</code>
          </div>
          <div>
            <label class="form-label">{{ $t('驱动') }}</label>
            <div class="detail-value">{{ detailData.driver }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('范围') }}</label>
            <div class="detail-value">{{ detailData.scope }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('子网') }}</label>
            <div class="detail-value">{{ detailData.subnet || '-' }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('网关') }}</label>
            <div class="detail-value">{{ detailData.gateway || '-' }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('内部网络') }}</label>
            <div class="detail-value">{{ detailData.internal ? $t('是') : $t('否') }}</div>
          </div>
          <div>
            <label class="form-label">IPv6</label>
            <div class="detail-value">{{ detailData.enableIPv6 ? $t('已启用') : $t('未启用') }}</div>
          </div>
        </div>
      </div>

      <!-- 已连接的容器 -->
      <div>
        <h2 class="section-title section-title-table">
          {{ $t('已连接容器') }}
          <span v-if="detailData.containers" class="text-slate-400 normal-case font-normal ml-1">({{ detailData.containers.length }})</span>
        </h2>
        <div v-if="detailData.containers && detailData.containers.length > 0" class="border-x border-b border-slate-200 rounded-b-xl overflow-hidden">
          <table class="w-full">
            <thead>
              <tr class="data-table-heading">
                <th class="th-sm">{{ $t('名称') }}</th>
                <th class="th-sm">IPv4</th>
                <th class="th-sm">{{ $t('MAC 地址') }}</th>
              </tr>
            </thead>
            <tbody class="data-table-body">
              <tr v-for="ct in detailData.containers" :key="ct.id" class="data-table-row">
                <td class="px-3 py-2">
                  <div class="flex items-center gap-1.5">
                    <div class="card-icon bg-purple-100">
                      <i class="fas fa-box text-purple-500 text-xs"></i>
                    </div>
                    <span class="text-sm text-slate-800">{{ ct.name || ct.id }}</span>
                  </div>
                </td>
                <td class="px-3 py-2 font-mono text-xs text-slate-600">{{ ct.ipv4 || '-' }}</td>
                <td class="px-3 py-2 font-mono text-xs text-slate-600">{{ ct.macAddress || '-' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="detail-value text-slate-400 py-8 text-center rounded-xl">
          {{ $t('暂无容器连接到此网络') }}
        </div>
      </div>
    </div>

    <!-- Empty -->
    <PageState v-else icon="fa-network-wired" :title="$t('未找到网络详情')" />
  </div>
</template>
