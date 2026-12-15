<script lang="ts">
import { Component, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import type { NodePortMapInfo } from '@/service/types'

import { nodeStatus } from '@/helper/node'
import { portmapAddress } from '@/helper/portmap'

import PageSearch from '@/component/page-search.vue'

import NodePortMapModal from './widget/node-portmap-modal.vue'
import PortMapActions from './widget/portmap-actions.vue'

@Component({
    components: { PageSearch, PortMapActions, NodePortMapModal }
})
class NodePortMaps extends Vue {
    portal = usePortal()
    @Ref readonly portmapModalRef!: InstanceType<typeof NodePortMapModal>

    // ─── 数据属性 ───
    searchText = ''
    private stopPoll: (() => void) | null = null

    // ─── 计算属性 ───
    // 把各节点的规则展开成一张表；已吊销的节点不会保留规则
    get items(): NodePortMapInfo[] {
        return this.portal.nodes.flatMap(node =>
            (node.portmaps || []).map(f => ({ ...f, node }))
        )
    }

    get filteredItems() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.items
        }
        return this.items.filter(item =>
            [this.listenAddress(item), item.proto, item.target, item.name, item.node.name]
                .some(value => (value || '').toLowerCase().includes(keyword))
        )
    }

    get canUpdate() {
        return this.portal.hasPerm('PUT /api/node/:id/portmap')
    }

    // ─── 监听器 ───
    @Watch('portal.initialized', { immediate: true })
    onInitialized(initialized: boolean) {
        if (initialized) {
            this.stopPoll ??= this.portal.nodePoll()
        }
    }

    // ─── 展示辅助 ───
    nodeStatusText(item: NodePortMapInfo) {
        return this.$t(nodeStatus(item.node).text)
    }

    nodeStatusClass(item: NodePortMapInfo) {
        return nodeStatus(item.node).cls
    }

    listenAddress(item: NodePortMapInfo) {
        return portmapAddress(item)
    }

    itemKey(item: NodePortMapInfo) {
        return `${item.node.id}/${item.proto}/${this.listenAddress(item)}`
    }

    // ─── 操作 ───
    openCreateModal() {
        if (!this.portal.nodes.some(node => node.status !== 'revoked')) {
            this.portal.showNotification('error', this.$t('暂无可用节点，请先在「节点管理」中接入节点'))
            return
        }
        this.portmapModalRef?.show(this.portal.nodes)
    }

    openEditModal(item: NodePortMapInfo) {
        this.portmapModalRef?.show(this.portal.nodes, item)
    }

    // ─── 生命周期 ───
    unmounted() {
        this.stopPoll?.()
    }
}

export default toNative(NodePortMaps)
</script>

<template>
  <div class="page">
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="title-group">
          <div class="page-icon bg-orange-500">
            <i class="fas fa-right-left text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('端口转发') }}</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('中控监听端口，经隧道转发到节点（TCP / UDP）') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="node-portmaps" :placeholder="$t('搜索端口、目标或备注...')" focus-color="orange" type-to-search />
          <button class="btn btn-secondary" :disabled="portal.nodesFetching" :aria-busy="portal.nodesFetching" @click="portal.nodeLoad()">
            <i :class="portal.nodesFetching ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('刷新') }}
          </button>
          <button v-if="canUpdate" class="btn btn-orange" @click="openCreateModal">
            <i class="fas fa-plus"></i>{{ $t('添加转发') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-orange-500">
            <i class="fas fa-right-left text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('端口转发') }}</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('节点端口转发') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" :disabled="portal.nodesFetching" :aria-busy="portal.nodesFetching" @click="portal.nodeLoad()">
            <i :class="['fas text-sm', portal.nodesFetching ? 'fa-spinner fa-spin' : 'fa-rotate']" aria-hidden="true"></i>
          </button>
          <button v-if="canUpdate" class="btn btn-orange btn-square" :title="$t('添加转发')" @click="openCreateModal">
            <i class="fas fa-plus text-sm"></i>
          </button>
        </div>
      </div>
    </div>

    <!-- 移动端搜索 -->
    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="node-portmaps" :placeholder="$t('搜索端口、目标或备注...')" width-class="w-full" focus-color="orange" />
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
        <p class="text-slate-600 font-medium mb-1">{{ $t('加载失败') }}</p>
        <p class="text-sm text-slate-400">{{ $t('请检查网络或权限后刷新重试') }}</p>
      </div>
    </div>

    <div v-else-if="filteredItems.length === 0" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-right-left text-4xl text-slate-300"></i>
        </div>
        <p class="text-slate-600 font-medium mb-1">{{ items.length === 0 ? $t('暂无转发规则') : $t('未找到匹配规则') }}</p>
        <p class="text-sm text-slate-400">{{ items.length === 0 ? $t('点击右上角「添加转发」，把节点端口转发到中控') : $t('尝试更换关键词或清空搜索条件') }}</p>
      </div>
    </div>

    <template v-else>
      <!-- 桌面端表格 -->
      <div class="card-table hidden md:block">
        <table class="w-full border-collapse">
          <thead>
            <tr class="bg-slate-100 border-b border-slate-200">
              <th class="th">{{ $t('监听地址') }}</th>
              <th class="w-24 th">{{ $t('协议') }}</th>
              <th class="th">{{ $t('节点') }}</th>
              <th class="th">{{ $t('目标地址') }}</th>
              <th class="w-32 th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="item in filteredItems" :key="itemKey(item)" class="hover:bg-slate-50 transition-colors">
              <td class="px-4 py-3 max-w-[280px]">
                <div class="inline-info">
                  <div class="row-icon bg-orange-400">
                    <i class="fas fa-right-left text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title font-mono">{{ listenAddress(item) }}</span>
                    <span v-if="item.name" class="item-subtitle">{{ item.name }}</span>
                  </div>
                </div>
              </td>
              <td class="td-text">
                <span class="badge-sm bg-orange-50 text-orange-700">{{ item.proto.toUpperCase() }}</span>
              </td>
              <td class="px-4 py-3 max-w-[240px]">
                <span class="text-sm text-slate-600 truncate block">{{ item.node.name }}</span>
                <span class="text-xs mt-0.5 block" :class="nodeStatusClass(item)">{{ nodeStatusText(item) }}</span>
              </td>
              <td class="td-text font-mono">{{ item.target }}</td>
              <td class="px-4 py-3">
                <PortMapActions :item="item" compact @edit="openEditModal" @success="portal.nodeRefreshAfterWrite()" />
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 移动端卡片 -->
      <div class="card-body md:hidden space-y-3">
        <div v-for="item in filteredItems" :key="itemKey(item)" class="card-interactive">
          <div class="card-info-row">
            <div class="list-icon bg-orange-400">
              <i class="fas fa-right-left text-white text-base"></i>
            </div>
            <div class="min-w-0">
              <span class="item-title-sm font-mono">{{ listenAddress(item) }}</span>
              <span v-if="item.name" class="item-subtitle">{{ item.name }}</span>
            </div>
          </div>

          <div class="card-prop-row-start">
            <span class="prop-label-start">{{ $t('协议') }}</span>
            <span class="badge-sm bg-orange-50 text-orange-700">{{ item.proto.toUpperCase() }}</span>
          </div>
          <div class="card-prop-row">
            <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('节点') }}</span>
            <span class="text-xs text-slate-500 min-w-0 flex-1 truncate" :title="item.node.name">{{ item.node.name }}</span>
            <span class="text-xs flex-shrink-0" :class="nodeStatusClass(item)">{{ nodeStatusText(item) }}</span>
          </div>
          <div class="card-prop-row-start">
            <span class="prop-label-start">{{ $t('目标地址') }}</span>
            <code class="code-chip bg-slate-100 min-w-0">{{ item.target }}</code>
          </div>

          <PortMapActions :item="item" @edit="openEditModal" @success="portal.nodeRefreshAfterWrite()" />
        </div>
      </div>
    </template>
  </div>

  <NodePortMapModal ref="portmapModalRef" @success="portal.nodeRefreshAfterWrite()" />
</template>
