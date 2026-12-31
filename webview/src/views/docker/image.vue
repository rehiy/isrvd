<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import api from '@/service/api'
import type { DockerImageDetail } from '@/service/types'

import { formatFileSize, formatTime } from '@/helper/format'

import DetailToolbar from '@/component/detail-toolbar.vue'
import PageState from '@/component/page-state.vue'

@Component({
    components: { DetailToolbar, PageState }
})
class ImageDetail extends Vue {
    inspectData: DockerImageDetail | null = null
    loading = false

    formatFileSize = formatFileSize
    formatTime = formatTime

    // 当前路由中的镜像 ID
    get imageId() {
        return this.$route.params.id as string
    }

    // 镜像的主要名称，没有标签时使用摘要中的名称
    get primaryTag() {
        const tag = this.repoTags.find(t => t && t !== '<none>:<none>')
        if (tag) {
            return tag
        }

        const digestName = this.digestImageName(this.repoDigests[0] || '')
        return digestName || this.shortHash(this.inspectData?.shortId || this.inspectData?.id || this.imageId) || this.$t('镜像详情')
    }

    // 镜像的短 ID
    get imageSubtitle() {
        return this.shortHash(this.inspectData?.id || this.imageId)
    }

    // 镜像标签
    get repoTags() {
        return this.inspectData?.repoTags || []
    }

    // 镜像摘要
    get repoDigests() {
        return this.inspectData?.repoDigests || []
    }

    // 环境变量列表
    get envList() {
        return this.inspectData?.env || []
    }

    // 标签列表
    get labelEntries() {
        if (!this.inspectData?.labels) {
            return []
        }
        return Object.entries(this.inspectData.labels)
    }

    // 镜像分层
    get layerDetails() {
        return this.inspectData?.layerDetails || []
    }

    // 入口命令
    get entrypointText() {
        return (this.inspectData?.entrypoint || []).join(' ')
    }

    // 默认命令
    get cmdText() {
        return (this.inspectData?.cmd || []).join(' ')
    }

    // 暴露的端口
    get exposedPortsText() {
        return (this.inspectData?.exposedPorts || []).join(', ')
    }

    // 去除 sha256 前缀
    stripSha256(value: string) {
        return value.startsWith('sha256:') ? value.slice(7) : value
    }

    // 缩短后的哈希
    shortHash(value: string) {
        if (!value) {
            return ''
        }
        const hash = this.stripSha256(value)
        return `sha256:${hash.slice(0, 12)}`
    }

    // 摘要中的镜像名称
    digestImageName(digest: string) {
        if (!digest) {
            return ''
        }
        const atIndex = digest.indexOf('@')
        if (atIndex <= 0) {
            return ''
        }
        return digest.slice(0, atIndex)
    }

    // 缩短摘要中的哈希
    formatDigest(digest: string) {
        const atIndex = digest.indexOf('@')
        if (atIndex <= 0) {
            return this.shortHash(digest)
        }
        return `${digest.slice(0, atIndex)}@${this.shortHash(digest.slice(atIndex + 1))}`
    }

    // 加载镜像详情
    async loadDetail() {
        this.loading = true
        try {
            const res = await api.dockerImageInspect(this.imageId)
            this.inspectData = res.payload ?? null
        } finally {
            this.loading = false
        }
    }

    mounted() {
        this.loadDetail()
    }
}

export default toNative(ImageDetail)
</script>

<template>
  <div class="page">
    <DetailToolbar
      icon="fa-compact-disc" icon-class="bg-blue-500"
      :title="primaryTag" :subtitle="imageSubtitle"
      :loading="loading" :refresh="loadDetail"
    />

    <PageState v-if="loading" loading />

    <div v-else-if="inspectData" class="card-body space-y-4 text-sm">
      <!-- 基本信息 & 平台信息 -->
      <div class="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <div>
          <h2 class="section-title">{{ $t('基本信息') }}</h2>
          <div class="space-y-3">
            <div>
              <label class="form-label">{{ $t('镜像 ID') }}</label>
              <code class="detail-value-mono">{{ inspectData.id }}</code>
            </div>
            <div>
              <label class="form-label">{{ $t('短 ID') }}</label>
              <code class="detail-value-mono">{{ shortHash(inspectData.shortId || inspectData.id) }}</code>
            </div>
            <div>
              <label class="form-label">{{ $t('创建时间') }}</label>
              <div class="detail-value">{{ formatTime(inspectData.created) }}</div>
            </div>
            <div>
              <label class="form-label">{{ $t('大小') }}</label>
              <div class="detail-value">{{ formatFileSize(inspectData.size) }}</div>
            </div>
            <div>
              <label class="form-label">{{ $t('层数') }}</label>
              <div class="detail-value">{{ inspectData.layers }}</div>
            </div>
            <div v-if="inspectData.author">
              <label class="form-label">{{ $t('作者') }}</label>
              <div class="detail-value">{{ inspectData.author }}</div>
            </div>
          </div>
        </div>

        <div>
          <h2 class="section-title">{{ $t('平台信息') }}</h2>
          <div class="space-y-3">
            <div>
              <label class="form-label">{{ $t('操作系统') }}</label>
              <div class="detail-value">{{ inspectData.os || '-' }}</div>
            </div>
            <div>
              <label class="form-label">{{ $t('架构') }}</label>
              <div class="detail-value">{{ inspectData.architecture || '-' }}</div>
            </div>
            <div>
              <label class="form-label">{{ $t('标签数') }}</label>
              <div class="detail-value">{{ repoTags.length }}</div>
            </div>
            <div>
              <label class="form-label">{{ $t('Digest 数') }}</label>
              <div class="detail-value">{{ repoDigests.length }}</div>
            </div>
          </div>
        </div>
      </div>

      <!-- 标签 & Digest -->
      <div class="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <div>
          <h2 class="section-title">{{ $t('标签') }}</h2>
          <div v-if="repoTags.length" class="space-y-2">
            <code v-for="tag in repoTags" :key="tag" class="detail-value-mono">{{ tag }}</code>
          </div>
          <div v-else class="detail-value text-slate-400 text-sm">{{ $t('无标签') }}</div>
        </div>

        <div>
          <h2 class="section-title">Digest</h2>
          <div v-if="repoDigests.length" class="space-y-2">
            <code v-for="digest in repoDigests" :key="digest" class="detail-value-mono" :title="digest">{{ formatDigest(digest) }}</code>
          </div>
          <div v-else class="detail-value text-slate-400 text-sm">{{ $t('无 Digest') }}</div>
        </div>
      </div>

      <!-- 运行配置 -->
      <div>
        <h2 class="section-title">{{ $t('运行配置') }}</h2>
        <div class="space-y-3">
          <div>
            <label class="form-label">{{ $t('工作目录') }}</label>
            <code class="detail-value-mono">{{ inspectData.workingDir || '-' }}</code>
          </div>
          <div>
            <label class="form-label">Entrypoint</label>
            <code class="detail-value-mono">{{ entrypointText || '-' }}</code>
          </div>
          <div>
            <label class="form-label">CMD</label>
            <code class="detail-value-mono">{{ cmdText || '-' }}</code>
          </div>
          <div>
            <label class="form-label">{{ $t('暴露端口') }}</label>
            <code class="detail-value-mono">{{ exposedPortsText || '-' }}</code>
          </div>
        </div>
      </div>

      <!-- 环境变量 -->
      <div>
        <h2 class="section-title">{{ $t('环境变量') }}</h2>
        <div v-if="envList.length" class="space-y-2">
          <code v-for="env in envList" :key="env" class="detail-value-mono">{{ env }}</code>
        </div>
        <div v-else class="detail-value text-slate-400 text-sm">{{ $t('无环境变量') }}</div>
      </div>

      <!-- Labels -->
      <div>
        <h2 class="section-title">Labels</h2>
        <div v-if="labelEntries.length" class="space-y-2">
          <div v-for="[key, value] in labelEntries" :key="key" class="detail-value-mono">
            <span class="text-slate-500">{{ key }}</span><span class="text-slate-300 mx-1">=</span><span class="text-slate-700">{{ value }}</span>
          </div>
        </div>
        <div v-else class="detail-value text-slate-400 text-sm">{{ $t('无标签') }}</div>
      </div>

      <!-- 层信息 -->
      <div>
        <h2 class="section-title section-title-table">
          {{ $t('层信息') }}
          <span class="text-slate-400 normal-case font-normal ml-1">（ {{ inspectData.layers }} {{ $t('个实际层，共') }} {{ layerDetails.length }} {{ $t('步）') }}</span>
        </h2>
        <div v-if="layerDetails.length" class="border-x border-b border-slate-200 rounded-b-xl overflow-hidden">
          <table class="w-full">
            <thead>
              <tr class="data-table-heading">
                <th class="th-sm w-10">#</th>
                <th class="th-sm w-28">{{ $t('大小') }}</th>
                <th class="th-sm">{{ $t('命令') }}</th>
                <th class="th-sm w-36">Digest</th>
              </tr>
            </thead>
            <tbody class="data-table-body">
              <tr v-for="(layer, idx) in layerDetails" :key="idx" class="data-table-row" :class="layer.empty ? 'opacity-50' : ''">
                <td class="px-3 py-2 text-center">
                  <span class="text-xs font-bold" :class="layer.empty ? 'text-slate-400' : 'text-slate-600'">{{ layerDetails.length - idx }}</span>
                </td>
                <td class="px-3 py-2 text-right">
                  <span v-if="!layer.empty" class="text-xs text-slate-500 tabular-nums">{{ formatFileSize(layer.size) }}</span>
                  <span v-else class="text-xs text-slate-400">{{ $t('空层') }}</span>
                </td>
                <td class="px-3 py-2">
                  <code class="text-xs font-mono text-slate-700 truncate block max-w-xs">{{ layer.createdBy || $t('(无命令)') }}</code>
                </td>
                <td class="px-3 py-2 text-right">
                  <code v-if="!layer.empty && layer.digest" class="text-xs font-mono text-slate-400 truncate block" :title="layer.digest">{{ formatDigest(layer.digest) }}</code>
                  <span v-else class="text-xs text-slate-300">-</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="detail-value text-slate-400 text-sm">{{ $t('无层信息') }}</div>
      </div>
    </div>

    <PageState v-else icon="fa-compact-disc" :title="$t('未找到镜像详情')" />
  </div>
</template>
