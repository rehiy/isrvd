<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import { canAccessRoute } from '@/router'

import { switchNode } from '@/helper/node'

import Dropdown from '@/component/dropdown.vue'

@Component({
    components: { Dropdown }
})
class NodeSwitcher extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    menuOpen = false

    // ─── 计算属性 ───

    // 可切换的节点
    get activeNodes() {
        return this.portal.nodes.filter(n => n.status === 'active')
    }

    // 当前是否在查看子节点
    get viewingNode() {
        return this.portal.currentNodeId !== ''
    }

    // 当前节点的显示名称
    get label() {
        if (!this.viewingNode) {
            return this.$t('中控')
        }
        return this.portal.nodes.find(n => n.id === this.portal.currentNodeId)?.name || this.$t('节点')
    }

    // ─── 监听器 ───
    // 展开时刷新节点列表
    @Watch('menuOpen')
    onMenuOpenChange(open: boolean) {
        if (open) {
            this.portal.nodeLoad(true)
        }
    }

    // ─── 方法 ───
    // 切换节点；详情页或目标节点无权访问的页面回到概览
    select(id: string) {
        this.menuOpen = false
        if (id === this.portal.currentNodeId) {
            return
        }
        // 详情页资源属于原节点；中控管理页面切到子节点时也回到概览
        const resetPage = Object.keys(this.$route.params).length > 0 || !canAccessRoute(this.$route, undefined, id)
        const hash = resetPage ? '#/overview' : window.location.hash
        switchNode(id, hash)
    }

    // ─── 生命周期 ───
    mounted() {
        this.portal.nodeLoad(true)
    }
}

export default toNative(NodeSwitcher)
</script>

<template>
  <Dropdown v-model:open="menuOpen" placement="bottom" align="right" max-height="360px">
    <template #trigger="{ toggle }">
      <button
        class="btn btn-ghost px-4 py-2 text-sm gap-2"
        :class="viewingNode
          ? 'text-primary-600 bg-primary-50 hover:bg-primary-100'
          : 'text-slate-600 hover:text-primary-600 hover:bg-primary-50'"
        :title="viewingNode ? $t('当前节点：{0}', label) : $t('切换节点')"
        @click="toggle"
      >
        <i class="fas fa-sitemap"></i>
        <span class="hidden sm:inline max-w-40 truncate">{{ label }}</span>
        <i class="fas fa-chevron-down header-btn-caret hidden sm:inline" :class="{ 'rotate-180': menuOpen }"></i>
      </button>
    </template>

    <!-- 中控 -->
    <button class="dropdown-item" :class="{ 'dropdown-item-active': !viewingNode }" @click="select('')">
      <i class="fas fa-circle text-[8px] text-emerald-500"></i>
      <span>{{ $t('中控') }}</span>
      <i v-if="!viewingNode" class="fas fa-check text-xs ml-auto"></i>
    </button>

    <!-- 已接入的受管机 -->
    <button
      v-for="node in activeNodes"
      :key="node.id"
      class="dropdown-item"
      :class="{ 'dropdown-item-active': node.id === portal.currentNodeId }"
      :disabled="!node.online && node.id !== portal.currentNodeId"
      @click="select(node.id)"
    >
      <i class="fas fa-circle text-[8px]" :class="node.online ? 'text-emerald-500' : 'text-slate-300'"></i>
      <span class="truncate max-w-48">{{ node.name }}</span>
      <span v-if="!node.online" class="text-xs ml-auto">{{ $t('离线') }}</span>
      <i v-else-if="node.id === portal.currentNodeId" class="fas fa-check text-xs ml-auto"></i>
    </button>

    <div v-if="activeNodes.length === 0" class="px-4 py-3 text-xs text-slate-400">{{ $t('暂无已接入的节点') }}</div>
  </Dropdown>
</template>
