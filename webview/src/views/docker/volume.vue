<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import api from '@/service/api'
import type { DockerVolumeDetail } from '@/service/types'

import { formatFileSize, formatTime } from '@/helper/format'

import DetailToolbar from '@/component/detail-toolbar.vue'
import PageState from '@/component/page-state.vue'

@Component({
    components: { DetailToolbar, PageState }
})
class VolumeDetail extends Vue {

    // ─── 数据属性 ───
    detailData: DockerVolumeDetail | null = null
    loading = false
    formatFileSize = formatFileSize
    formatTime = formatTime

    // 当前路由中的数据卷名称
    get volumeName() {
        return decodeURIComponent(this.$route.params.name as string)
    }

    // ─── 方法 ───
    // 加载数据卷详情
    async loadDetail() {
        this.loading = true
        try {
            const res = await api.dockerVolumeInspect(this.volumeName)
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

export default toNative(VolumeDetail)
</script>

<template>
  <div class="page">
    <DetailToolbar
      icon="fa-database" icon-class="bg-amber-500"
      :title="$t('数据卷详情')" :subtitle="detailData?.name || volumeName"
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
          <div>
            <label class="form-label">{{ $t('驱动') }}</label>
            <div class="detail-value">{{ detailData.driver }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('范围') }}</label>
            <div class="detail-value">{{ detailData.scope }}</div>
          </div>
          <div class="col-span-2">
            <label class="form-label">{{ $t('挂载点') }}</label>
            <code class="detail-value-mono">{{ detailData.mountpoint }}</code>
          </div>
          <div>
            <label class="form-label">{{ $t('创建时间') }}</label>
            <div class="detail-value">{{ formatTime(detailData.createdAt) }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('占用空间') }}</label>
            <div class="detail-value">{{ detailData.size > 0 ? formatFileSize(detailData.size) : '-' }}</div>
          </div>
          <div>
            <label class="form-label">{{ $t('引用数') }}</label>
            <div class="detail-value">{{ detailData.refCount >= 0 ? detailData.refCount : '-' }}</div>
          </div>
        </div>
      </div>

      <!-- 使用此卷的容器 -->
      <div>
        <h2 class="section-title section-title-table">
          {{ $t('使用此卷的容器') }}
          <span v-if="detailData.usedBy" class="text-slate-400 normal-case font-normal ml-1">({{ detailData.usedBy.length }})</span>
        </h2>
        <div v-if="detailData.usedBy && detailData.usedBy.length > 0" class="border-x border-b border-slate-200 rounded-b-xl overflow-hidden">
          <table class="w-full">
            <thead>
              <tr class="data-table-heading">
                <th class="th-sm">{{ $t('名称') }}</th>
                <th class="th-sm">{{ $t('挂载路径') }}</th>
                <th class="th-sm">{{ $t('权限') }}</th>
              </tr>
            </thead>
            <tbody class="data-table-body">
              <tr v-for="ct in detailData.usedBy" :key="ct.id" class="data-table-row">
                <td class="px-3 py-2">
                  <div class="flex items-center gap-1.5">
                    <div class="card-icon bg-amber-100">
                      <i class="fas fa-box text-amber-500 text-xs"></i>
                    </div>
                    <span class="text-sm text-slate-800">{{ ct.name || ct.id }}</span>
                  </div>
                </td>
                <td class="px-3 py-2 font-mono text-xs text-slate-600">{{ ct.mountPath }}</td>
                <td class="px-3 py-2 text-xs text-slate-600">{{ ct.readOnly ? $t('只读') : $t('读写') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="detail-value text-slate-400 py-8 text-center rounded-xl">
          {{ $t('暂无容器使用此数据卷') }}
        </div>
      </div>
    </div>

    <!-- Empty -->
    <PageState v-else icon="fa-database" :title="$t('未找到数据卷详情')" />
  </div>
</template>
