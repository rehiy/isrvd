<script lang="ts">
import { Component, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { NodeInfo, SystemInfo } from '@/service/types'

import { formatTime } from '@/helper/format'
import { NODE_LIST_PERM, nodeMissingFeatures, nodeStatus } from '@/helper/node'

import PageSearch from '@/component/page-search.vue'

import NodeActions from './widget/node-actions.vue'
import NodeCreateModal from './widget/node-create-modal.vue'
import NodeEditModal from './widget/node-edit-modal.vue'
import NodeUpgradeModal from './widget/node-upgrade-modal.vue'

@Component({
    components: { PageSearch, NodeActions, NodeCreateModal, NodeEditModal, NodeUpgradeModal }
})
class NodeManage extends Vue {
    portal = usePortal()
    @Ref readonly editModalRef!: InstanceType<typeof NodeEditModal>
    @Ref readonly upgradeModalRef!: InstanceType<typeof NodeUpgradeModal>
    @Ref readonly createModalRef!: InstanceType<typeof NodeCreateModal>

    // ─── 数据属性 ───
    searchText = ''
    centerSystem: SystemInfo | null = null
    centerVersion = ''
    private stopPoll: (() => void) | null = null
    private lifetime = new AbortController()

    // ─── 计算属性 ───
    get canUpgrade() {
        return this.portal.initialized && !this.portal.currentNodeId && this.portal.hasPerm(NODE_LIST_PERM)
            && this.portal.hasPerm('GET /api/overview/version')
            && (this.portal.hasRouteGrant('POST /api/overview/upgrade')
                || (this.portal.hasRouteGrant('GET /api/docker/containers') && this.portal.hasRouteGrant('POST /api/docker/container')))
    }

    get filteredNodes() {
        const keyword = this.searchText.trim().toLowerCase()
        const system = this.centerSystem
        const center = {
            id: '', name: this.$t('中控'), hostname: system?.hostName,
            os: system?.platform, arch: system?.kernelArch,
            status: 'active', online: true, agentVersion: this.centerVersion
        }
        return [center, ...this.portal.nodes].flatMap(node => {
            const status = nodeStatus(node)
            const statusLabel = this.$t(status.text)
            const { id, name, hostname, os, arch, agentVersion } = node
            if (keyword && ![name, hostname, id, os, arch, agentVersion, statusLabel]
                .some(value => value?.toLowerCase().includes(keyword))) {
                return []
            }
            const managed = 'latency' in node ? node : undefined
            const missing = managed?.status === 'active' && managed.online ? nodeMissingFeatures(managed) : []
            const createdAt = managed?.createdAt
            return [{
                id, name, hostname, managed, statusLabel, statusClass: status.cls,
                upgradable: this.canUpgrade && node.status === 'active' && node.online,
                platform: [os, arch].filter(Boolean).join(' / ') || '-',
                version: agentVersion || '-',
                latency: managed?.online ? `${managed.latency} ms` : '-',
                createdAt: formatTime(createdAt?.startsWith('0001-01-01T') ? undefined : createdAt),
                featureHint: missing.length
                    ? this.$t('部分功能不可用：{0}，请升级节点程序', missing.map(name => this.$t(name)).join('、'))
                    : ''
            }]
        })
    }

    // ─── 监听器 ───
    @Watch('portal.initialized', { immediate: true })
    onInitialized(initialized: boolean) {
        if (initialized) {
            this.stopPoll ??= this.portal.nodePoll()
            this.loadCenterInfo()
        }
    }

    // ─── 操作 ───
    loadCenterInfo() {
        const { signal } = this.lifetime
        if (this.portal.hasPerm('GET /api/monitor/host')) {
            api.monitorHostInspect({ since: 0 }, signal).then(({ payload }) => {
                this.centerSystem = payload?.data?.system ?? null
            }).catch(() => {})
        }
        if (this.portal.hasPerm('GET /api/overview/version')) {
            api.overviewCurrentVersion(signal).then(({ payload }) => {
                this.centerVersion = payload?.current ?? ''
            }).catch(() => {})
        }
    }

    openCreateModal() {
        this.createModalRef.show()
    }

    openEditModal(node: NodeInfo) {
        this.editModalRef.show(node)
    }

    // ─── 生命周期 ───
    unmounted() {
        this.stopPoll?.()
        this.lifetime.abort()
    }
}

export default toNative(NodeManage)
</script>

<template>
  <div class="page">
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="title-group">
          <div class="page-icon bg-orange-500">
            <i class="fas fa-sitemap text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('节点管理') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('接入受管机，并切换到节点进行管理') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="node" :placeholder="$t('搜索节点、主机名或系统...')" focus-color="orange" type-to-search />
          <button v-if="canUpgrade" class="btn btn-secondary" @click="upgradeModalRef.show()">
            <i class="fas fa-cloud-arrow-down" aria-hidden="true"></i>{{ $t('节点更新') }}
          </button>
          <button class="btn btn-secondary" :disabled="portal.nodesFetching" :aria-busy="portal.nodesFetching" @click="portal.nodeLoad()">
            <i :class="portal.nodesFetching ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('刷新') }}
          </button>
          <button v-if="portal.hasPerm('POST /api/node')" class="btn btn-orange" @click="openCreateModal">
            <i class="fas fa-plus"></i>{{ $t('接入节点') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-orange-500">
            <i class="fas fa-sitemap text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text whitespace-normal">{{ $t('节点管理') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('接入并管理受管机') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button v-if="canUpgrade" class="btn btn-secondary btn-square" :title="$t('节点更新')" :aria-label="$t('节点更新')" @click="upgradeModalRef.show()">
            <i class="fas fa-cloud-arrow-down text-sm" aria-hidden="true"></i>
          </button>
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" :disabled="portal.nodesFetching" :aria-busy="portal.nodesFetching" @click="portal.nodeLoad()">
            <i :class="['fas text-sm', portal.nodesFetching ? 'fa-spinner fa-spin' : 'fa-rotate']" aria-hidden="true"></i>
          </button>
          <button v-if="portal.hasPerm('POST /api/node')" class="btn btn-orange btn-square" :title="$t('接入节点')" @click="openCreateModal">
            <i class="fas fa-plus text-sm"></i>
          </button>
        </div>
      </div>
    </div>

    <!-- 移动端搜索 -->
    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="node" :placeholder="$t('搜索节点、主机名或系统...')" width-class="w-full" focus-color="orange" />
    </div>

    <!-- Loading -->
    <div v-if="portal.nodesLoading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <div v-else-if="portal.nodesLoadFailed && portal.nodes.length === 0" class="card-body">
      <div class="empty-state" role="status">
        <div class="empty-state-icon">
          <i class="fas fa-triangle-exclamation text-4xl text-amber-500"></i>
        </div>
        <p class="empty-state-title">{{ $t('加载失败') }}</p>
        <p class="empty-state-description">{{ $t('请检查网络或权限后刷新重试') }}</p>
      </div>
    </div>

    <div v-else-if="filteredNodes.length === 0" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-sitemap text-4xl text-slate-300"></i>
        </div>
        <p class="empty-state-title">{{ $t('未找到匹配节点') }}</p>
        <p class="empty-state-description">{{ $t('尝试更换关键词或清空搜索条件') }}</p>
      </div>
    </div>

    <template v-else>
      <!-- 桌面端表格 -->
      <div class="card-table card-table-desktop">
        <table class="data-table">
          <thead>
            <tr class="data-table-heading">
              <th class="th">{{ $t('节点') }}</th>
              <th class="w-32 th">{{ $t('状态') }}</th>
              <th class="th">{{ $t('系统') }}</th>
              <th class="th">{{ $t('版本') }}</th>
              <th class="w-24 th">{{ $t('延迟') }}</th>
              <th class="w-36 th">{{ $t('创建时间') }}</th>
              <th class="w-44 th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="data-table-body">
            <tr v-for="node in filteredNodes" :key="node.id" class="data-table-row">
              <td class="td-resource">
                <div class="inline-info">
                  <div class="row-icon bg-orange-400">
                    <i class="fas text-white text-sm" :class="node.id ? 'fa-server' : 'fa-sitemap'"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ node.name }}</span>
                    <span v-if="node.hostname || node.id" :class="node.hostname ? 'item-subtitle' : 'item-subtitle-mono'">{{ node.hostname || node.id }}</span>
                  </div>
                </div>
              </td>
              <td class="td-text">
                <span :class="node.statusClass">{{ node.statusLabel }}</span>
                <i v-if="node.featureHint" class="fas fa-triangle-exclamation text-amber-500 text-xs ml-1.5" :title="node.featureHint"></i>
              </td>
              <td class="td-text">{{ node.platform }}</td>
              <td class="td-text">
                <div class="inline-info">
                  <span>{{ node.version }}</span>
                  <button v-if="node.upgradable" type="button" class="btn-icon btn-icon-blue" :title="$t('检查更新')" :aria-label="$t('检查更新') + ' · ' + node.name" @click="upgradeModalRef.show(node.id)">
                    <i class="fas fa-cloud-arrow-down text-xs" aria-hidden="true"></i>
                  </button>
                </div>
              </td>
              <td class="td-text">{{ node.latency }}</td>
              <td class="td-text whitespace-nowrap">{{ node.createdAt }}</td>
              <td class="px-4 py-3">
                <NodeActions v-if="node.managed" :node="node.managed" compact @edit="openEditModal" @success="portal.nodeRefreshAfterWrite()" />
              </td>
            </tr>
            <tr v-if="portal.nodes.length === 0" class="data-table-row">
              <td colspan="7" class="px-4 py-6 text-center text-xs text-slate-400">{{ $t('点击右上角「接入节点」生成令牌，并在受管机上以 agent 模式启动') }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 移动端卡片 -->
      <div class="card-list-mobile">
        <div v-for="node in filteredNodes" :key="node.id" class="card-interactive">
          <div class="card-info-row">
            <div class="list-icon bg-orange-400">
              <i class="fas text-white text-base" :class="node.id ? 'fa-server' : 'fa-sitemap'"></i>
            </div>
            <div class="min-w-0">
              <span class="item-title-sm">{{ node.name }}</span>
              <span v-if="node.hostname || node.id" :class="node.hostname ? 'item-subtitle' : 'item-subtitle-mono'">{{ node.hostname || node.id }}</span>
            </div>
          </div>

          <div class="card-prop-row">
            <span class="prop-label">{{ $t('状态') }}</span>
            <span class="text-xs" :class="node.statusClass">{{ node.statusLabel }}</span>
            <i v-if="node.featureHint" class="fas fa-triangle-exclamation text-amber-500 text-xs ml-1.5" :title="node.featureHint"></i>
          </div>
          <div v-for="(value, label) in { '系统': node.platform, '版本': node.version, '延迟': node.latency, '创建时间': node.createdAt }" :key="label" class="card-prop-row">
            <span class="prop-label">{{ $t(label) }}</span>
            <span class="inline-info text-xs text-slate-500">
              {{ value }}
              <button v-if="label === '版本' && node.upgradable" type="button" class="btn-icon btn-icon-blue" :title="$t('检查更新')" :aria-label="$t('检查更新') + ' · ' + node.name" @click="upgradeModalRef.show(node.id)">
                <i class="fas fa-cloud-arrow-down text-xs" aria-hidden="true"></i>
              </button>
            </span>
          </div>

          <NodeActions v-if="node.managed" :node="node.managed" @edit="openEditModal" @success="portal.nodeRefreshAfterWrite()" />
        </div>
        <p v-if="portal.nodes.length === 0" class="px-1 text-xs text-slate-400">{{ $t('点击右上角「接入节点」生成令牌，并在受管机上以 agent 模式启动') }}</p>
      </div>
    </template>
  </div>

  <NodeUpgradeModal v-if="canUpgrade" ref="upgradeModalRef" @success="loadCenterInfo" />
  <NodeCreateModal ref="createModalRef" @success="portal.nodeRefreshAfterWrite()" />
  <NodeEditModal ref="editModalRef" @success="portal.nodeRefreshAfterWrite()" />
</template>
