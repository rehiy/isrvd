<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { SwarmNodeInfo } from '@/service/types'

import { copyToClipboard } from '@/helper/dom'

import BaseModal from '@/component/modal.vue'
import PageSearch from '@/component/page-search.vue'

import NodeLabelModal from './widget/node-label-modal.vue'

const joinRoles = [
    { key: 'worker', label: 'Worker' },
    { key: 'manager', label: 'Manager' }
] as const

type JoinRole = typeof joinRoles[number]['key']

@Component({ components: { BaseModal, NodeLabelModal, PageSearch } })
class Nodes extends Vue {
    portal = usePortal()
    @Ref readonly labelModalRef!: InstanceType<typeof NodeLabelModal>

    // ─── 数据属性 ───
    nodes: SwarmNodeInfo[] = []
    loading = false
    searchText = ''
    showJoinModal = false
    joinTokens: { worker: string; manager: string } | null = null
    joinTokensLoading = false
    readonly joinRoles = joinRoles
    joinAddr = ''
    copiedCommands: Partial<Record<JoinRole, symbol>> = {}

    get trimmedJoinAddr() {
        return this.joinAddr.trim()
    }

    get canEditLabels() {
        return this.portal.hasPerm('GET /api/swarm/node/:id') && this.portal.hasPerm('PUT /api/swarm/node/:id/labels')
    }

    get filteredNodes() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.nodes
        }
        return this.nodes.filter((n: SwarmNodeInfo) =>
            (n.hostname || '').toLowerCase().includes(keyword) ||
            (n.id || '').toLowerCase().includes(keyword) ||
            (n.role || '').toLowerCase().includes(keyword) ||
            (n.availability || '').toLowerCase().includes(keyword) ||
            (n.state || '').toLowerCase().includes(keyword) ||
            (n.addr || '').toLowerCase().includes(keyword) ||
            (n.engineVersion || '').toLowerCase().includes(keyword)
        )
    }

    // ─── 方法 ───
    availabilityClass(availability: string) {
        switch (availability) {
            case 'active': return 'text-emerald-600 font-medium'
            case 'drain':
            case 'pause': return 'text-amber-600 font-medium'
            default: return 'text-slate-500'
        }
    }

    async loadNodes() {
        this.loading = true
        try {
            const res = await api.swarmNodeList()
            const list = res.payload || []
            // leader 节点排最前
            this.nodes = list.sort((a: SwarmNodeInfo, b: SwarmNodeInfo) => (b.leader ? 1 : 0) - (a.leader ? 1 : 0))
        } finally {
            this.loading = false
        }
    }

    handleLabelEdit(node: SwarmNodeInfo) {
        if (this.canEditLabels) {
            this.labelModalRef.show(node.id)
        }
    }

    handleNodeAction(node: SwarmNodeInfo, action: 'drain' | 'active' | 'pause' | 'remove') {
        const actions = {
            drain: { label: '排空', icon: 'fa-arrow-down', color: 'amber' },
            active: { label: '激活', icon: 'fa-play', color: 'emerald' },
            pause: { label: '暂停', icon: 'fa-pause', color: 'slate' },
            remove: { label: '移除', icon: 'fa-trash', color: 'red' }
        }
        const { label: actionLabel, icon, color } = actions[action]
        const label = this.$t(actionLabel)
        this.portal.showConfirm({
            title: this.$t('{0}节点', label),
            message: this.$t('确定要{0}节点 <strong class="text-slate-900">{1}</strong> 吗？', label, node.hostname),
            icon,
            iconColor: color,
            confirmText: this.$t('确认{0}', label),
            danger: action === 'remove',
            onConfirm: async () => {
                await api.swarmNodeAction(node.id, action)
                this.portal.showNotification('success', this.$t('节点{0}成功', label))
                this.loadNodes()
            }
        })
    }

    async openJoinModal() {
        this.showJoinModal = true
        this.joinTokensLoading = true
        this.joinTokens = null
        this.copiedCommands = {}
        try {
            const res = await api.swarmJoinToken()
            this.joinTokens = res.payload || null
        } finally {
            this.joinTokensLoading = false
        }
    }

    joinCommandPrefix(token: string) {
        return `docker swarm join --token ${token}`
    }

    async copyJoinCommand(role: JoinRole, event: MouseEvent) {
        const addr = this.trimmedJoinAddr
        if (!this.joinTokens || !addr) {
            return
        }
        const command = `${this.joinCommandPrefix(this.joinTokens[role])} ${addr}`
        const ok = await copyToClipboard(command, event.currentTarget)
        if (ok) {
            const feedback = Symbol()
            this.copiedCommands[role] = feedback
            setTimeout(() => {
                if (this.copiedCommands[role] === feedback) {
                    delete this.copiedCommands[role]
                }
            }, 2000)
        } else {
            this.portal.showNotification('error', this.$t('复制失败，请手动复制'))
        }
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadNodes()
    }
}

export default toNative(Nodes)
</script>

<template>
  <div>
    <div class="page">
      <div class="page-toolbar">
        <!-- 桌面端 -->
        <div class="toolbar-desktop">
          <div class="flex items-center gap-3">
            <div class="page-icon bg-blue-500">
              <i class="fas fa-server text-white"></i>
            </div>
            <div>
              <h1 class="title-text">{{ $t('节点') }}</h1>
              <p class="title-subtitle">{{ $t('管理 Swarm 集群节点') }}</p>
            </div>
          </div>
          <div class="action-group">
            <PageSearch v-model="searchText" search-key="swarm-nodes" :placeholder="$t('请输入搜索关键词...')" focus-color="blue" type-to-search />
            <button class="btn btn-secondary" @click="loadNodes">
              <i class="fas fa-rotate"></i>{{ $t('刷新') }}
            </button>
            <button v-if="portal.hasPerm('GET /api/swarm/token')" class="btn btn-blue" @click="openJoinModal">
              <i class="fas fa-plus"></i>{{ $t('加入集群') }}
            </button>
          </div>
        </div>
        <!-- 移动端 -->
        <div class="toolbar-mobile">
          <div class="title-group flex-1">
            <div class="page-icon bg-blue-500">
              <i class="fas fa-server text-white"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ $t('节点') }}</h1>
              <p class="title-subtitle-truncate">{{ $t('管理 Swarm 集群节点') }}</p>
            </div>
          </div>
          <div class="action-group-sm">
            <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadNodes">
              <i class="fas fa-rotate text-sm"></i>
            </button>
            <button v-if="portal.hasPerm('GET /api/swarm/token')" class="btn btn-blue btn-square" :title="$t('加入集群')" @click="openJoinModal">
              <i class="fas fa-plus text-sm"></i>
            </button>
          </div>
        </div>
      </div>
      <div class="mobile-search">
        <PageSearch v-model="searchText" search-key="swarm-nodes" :placeholder="$t('请输入搜索关键词...')" width-class="w-full" focus-color="blue" />
      </div>

      <div v-if="loading" class="card-body">
        <div class="empty-state">
          <div class="spinner-lg"></div>
          <p class="text-slate-500">{{ $t('加载中...') }}</p>
        </div>
      </div>
      <div v-else-if="filteredNodes.length === 0" class="card-body">
        <div class="empty-state">
          <div class="empty-state-icon">
            <i class="fas fa-server text-4xl text-slate-300"></i>
          </div>
          <p class="empty-state-title">{{ nodes.length === 0 ? $t('暂无节点') : $t('未找到匹配节点') }}</p>
          <p class="empty-state-description">{{ nodes.length === 0 ? $t('当前集群没有可用节点') : $t('尝试更换关键词或清空搜索条件') }}</p>
        </div>
      </div>

      <template v-else>
        <!-- 桌面端表格视图 -->
        <div class="card-table card-table-desktop">
          <table class="data-table">
            <thead>
              <tr class="data-table-heading">
                <th class="th">{{ $t('主机名') }}</th>
                <th class="w-24 th">{{ $t('角色') }}</th>
                <th class="w-28 th">{{ $t('状态') }}</th>
                <th class="w-28 th">{{ $t('可用性') }}</th>
                <th class="th">{{ $t('IP 地址') }}</th>
                <th class="w-28 th">{{ $t('引擎版本') }}</th>
                <th class="w-60 th-right">{{ $t('操作') }}</th>
              </tr>
            </thead>
            <tbody class="data-table-body">
              <tr v-for="n in filteredNodes" :key="n.id" class="data-table-row">
                <td class="td-resource">
                  <div class="inline-info">
                    <div class="row-icon bg-blue-400">
                      <i class="fas fa-server text-white text-sm"></i>
                    </div>
                    <div class="min-w-0">
                      <router-link v-if="portal.hasPerm('GET /api/swarm/node/:id')" :to="`/swarm/node/${n.id}`" class="font-medium text-slate-800 hover:text-blue-600 transition-colors truncate block">{{ n.hostname }}</router-link>
                      <span v-else class="item-title">{{ n.hostname }}</span>
                      <span class="item-subtitle-mono">{{ n.id }}</span>
                    </div>
                  </div>
                </td>
                <td class="px-4 py-3 text-xs capitalize">
                  <span :class="n.role === 'manager' ? 'text-indigo-600 font-medium' : 'text-slate-500'" class="whitespace-nowrap">{{ n.role }}</span>
                </td>
                <td class="px-4 py-3 text-xs capitalize">
                  <span :class="n.state === 'ready' ? 'text-emerald-600 font-medium' : n.state === 'down' ? 'text-red-500 font-medium' : 'text-slate-500'">{{ n.state }}</span>
                </td>
                <td class="px-4 py-3 text-xs capitalize">
                  <span :class="availabilityClass(n.availability)">{{ n.availability }}</span>
                </td>
                <td class="px-4 py-3 font-mono text-xs text-slate-500">{{ n.addr || '-' }}</td>
                <td class="px-4 py-3 text-xs text-slate-500">{{ n.engineVersion || '-' }}</td>
                <td class="px-4 py-3">
                  <div class="table-actions">
                    <button v-if="portal.hasPerm('GET /api/swarm/node/:id')" class="btn-icon btn-icon-slate" :title="$t('查看详情')" :aria-label="$t('查看详情')" @click="$router.push(`/swarm/node/${n.id}`)"><i class="fas fa-circle-info text-xs"></i></button>
                    <button v-if="canEditLabels" type="button" class="btn-icon btn-icon-blue" :title="$t('编辑标签')" :aria-label="$t('编辑标签')" @click="handleLabelEdit(n)"><i class="fas fa-pen text-xs"></i></button>
                    <button v-if="n.availability !== 'active' && portal.hasPerm('POST /api/swarm/node/:id/action')" class="btn-icon btn-icon-emerald" :title="$t('激活')" :aria-label="$t('激活')" @click="handleNodeAction(n, 'active')"><i class="fas fa-play text-xs"></i></button>
                    <button v-if="n.availability !== 'drain' && portal.hasPerm('POST /api/swarm/node/:id/action')" class="btn-icon btn-icon-amber" :title="$t('排空')" :aria-label="$t('排空')" @click="handleNodeAction(n, 'drain')"><i class="fas fa-arrow-down text-xs"></i></button>
                    <button v-if="n.availability !== 'pause' && portal.hasPerm('POST /api/swarm/node/:id/action')" class="btn-icon btn-icon-slate" :title="$t('暂停')" :aria-label="$t('暂停')" @click="handleNodeAction(n, 'pause')"><i class="fas fa-pause text-xs"></i></button>
                    <button v-if="portal.hasPerm('POST /api/swarm/node/:id/action')" :disabled="n.leader" class="btn-icon btn-icon-red" :title="n.leader ? $t('不能移除 Leader 节点') : $t('移除')" :aria-label="n.leader ? $t('不能移除 Leader 节点') : $t('移除')" @click="n.leader ? null : handleNodeAction(n, 'remove')"><i class="fas fa-trash text-xs"></i></button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- 移动端卡片视图 -->
        <div class="card-list-mobile">
          <div v-for="n in filteredNodes" :key="n.id" class="card-interactive">
            <!-- 顶部：主机名和图标 -->
            <div class="card-info-row">
              <div class="list-icon bg-blue-400">
                <i class="fas fa-server text-white text-base"></i>
              </div>
              <div class="min-w-0">
                <router-link v-if="portal.hasPerm('GET /api/swarm/node/:id')" :to="`/swarm/node/${n.id}`" class="font-medium text-slate-800 hover:text-blue-600 transition-colors text-sm truncate block">{{ n.hostname }}</router-link>
                <span v-else class="item-title-sm">{{ n.hostname }}</span>
                <span class="item-subtitle-mono">{{ n.id }}</span>
              </div>
            </div>
            
            <!-- 角色 | 状态（关联：节点身份与健康） -->
            <div class="flex items-center gap-1.5 mb-3 flex-nowrap">
              <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('角色') }}</span>
              <span :class="n.role === 'manager' ? 'text-indigo-600 font-medium' : 'text-slate-600'" class="text-xs capitalize whitespace-nowrap flex-shrink-0">{{ n.role }}</span>
              <span class="text-xs text-slate-200">|</span>
              <span class="text-xs text-slate-400">{{ $t('状态') }}</span>
              <span :class="n.state === 'ready' ? 'text-emerald-600 font-medium' : n.state === 'down' ? 'text-red-500 font-medium' : 'text-slate-500'" class="text-xs capitalize">{{ n.state }}</span>
            </div>
            <!-- 可用性（调度状态，独立） -->
            <div class="card-prop-row">
              <span class="prop-label">{{ $t('可用性') }}</span>
              <span :class="availabilityClass(n.availability)" class="text-xs capitalize">{{ n.availability }}</span>
            </div>
            <!-- IP 地址（独立） -->
            <div class="card-prop-row">
              <span class="prop-label">{{ $t('IP 地址') }}</span>
              <span class="text-xs text-slate-600 font-mono">{{ n.addr || '-' }}</span>
            </div>
            <!-- 引擎版本（独立） -->
            <div class="card-prop-row">
              <span class="prop-label">{{ $t('引擎版本') }}</span>
              <span class="text-xs text-slate-500">{{ n.engineVersion || '-' }}</span>
            </div>
            
            <!-- 底部：操作按钮 -->
            <div class="card-actions">
              <button v-if="portal.hasPerm('GET /api/swarm/node/:id')" class="btn-icon btn-icon-slate" :title="$t('查看详情')" @click="$router.push(`/swarm/node/${n.id}`)">
                <i class="fas fa-circle-info text-xs"></i><span class="text-xs ml-1">{{ $t('详情') }}</span>
              </button>
              <button v-if="canEditLabels" type="button" class="btn-icon btn-icon-blue" :title="$t('编辑标签')" :aria-label="$t('编辑标签')" @click="handleLabelEdit(n)">
                <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑标签') }}</span>
              </button>
              <button v-if="n.availability !== 'active' && portal.hasPerm('POST /api/swarm/node/:id/action')" class="btn-icon btn-icon-emerald" :title="$t('激活')" @click="handleNodeAction(n, 'active')">
                <i class="fas fa-play text-xs"></i><span class="text-xs ml-1">{{ $t('激活') }}</span>
              </button>
              <button v-if="n.availability !== 'drain' && portal.hasPerm('POST /api/swarm/node/:id/action')" class="btn-icon btn-icon-amber" :title="$t('排空')" @click="handleNodeAction(n, 'drain')">
                <i class="fas fa-arrow-down text-xs"></i><span class="text-xs ml-1">{{ $t('排空') }}</span>
              </button>
              <button v-if="n.availability !== 'pause' && portal.hasPerm('POST /api/swarm/node/:id/action')" class="btn-icon btn-icon-slate" :title="$t('暂停')" @click="handleNodeAction(n, 'pause')">
                <i class="fas fa-pause text-xs"></i><span class="text-xs ml-1">{{ $t('暂停') }}</span>
              </button>
              <button v-if="portal.hasPerm('POST /api/swarm/node/:id/action')" :disabled="n.leader" class="btn-icon btn-icon-red" :title="n.leader ? $t('不能移除 Leader 节点') : $t('移除')" @click="n.leader ? null : handleNodeAction(n, 'remove')">
                <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('移除') }}</span>
              </button>
            </div>
          </div>
        </div>
      </template>
    </div>
  </div>

  <NodeLabelModal ref="labelModalRef" @success="loadNodes" />

  <!-- 加入集群弹窗 -->
  <BaseModal v-model="showJoinModal" :title="$t('加入集群')" :loading="joinTokensLoading" allow-close-while-loading :show-confirm="false">
    <div v-if="joinTokensLoading" class="empty-state">
      <div class="spinner-lg"></div>
      <p class="text-slate-500">{{ $t('加载中...') }}</p>
    </div>
    <div v-else-if="joinTokens" class="space-y-4">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('Manager 地址') }} <span class="text-red-500">*</span></span>
          <input
            v-model="joinAddr"
            type="text"
            class="input"
            placeholder="192.0.2.10:2377"
            :aria-describedby="trimmedJoinAddr ? undefined : 'swarm-join-address-help'"
            required
          />
        </label>
        <p v-if="!trimmedJoinAddr" id="swarm-join-address-help" class="form-help">{{ $t('请输入 Manager 地址') }}</p>
      </div>
      <div class="space-y-3">
        <section v-for="role in joinRoles" :key="role.key" :aria-labelledby="`swarm-join-${role.key}`" class="space-y-1">
          <div class="flex items-center justify-between gap-3">
            <h2 :id="`swarm-join-${role.key}`" class="text-sm font-semibold text-slate-700">{{ $t('{0} 加入命令', role.label) }}</h2>
            <button
              type="button"
              class="btn-icon-sm shrink-0 bg-slate-50 enabled:not-data-success:text-slate-600"
              :disabled="!trimmedJoinAddr"
              :data-success="copiedCommands[role.key] ? '' : undefined"
              :aria-label="`${$t('复制命令')} · ${role.label}`"
              :title="copiedCommands[role.key] ? $t('已复制') : $t('复制命令')"
              @click="copyJoinCommand(role.key, $event)"
            >
              <i :class="copiedCommands[role.key] ? 'fas fa-check' : 'fas fa-copy'" class="text-xs" aria-hidden="true"></i>
            </button>
          </div>
          <pre class="terminal-surface text-emerald-400 rounded-xl p-4 text-xs font-mono overflow-x-auto whitespace-pre-wrap break-all">{{ joinCommandPrefix(joinTokens[role.key]) }} <template v-if="trimmedJoinAddr">{{ trimmedJoinAddr }}</template><strong v-else class="text-amber-300 underline underline-offset-2">&lt;manager-addr&gt;:2377</strong></pre>
        </section>
      </div>
    </div>
  </BaseModal>
</template>
