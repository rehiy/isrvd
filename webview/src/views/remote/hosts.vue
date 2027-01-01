<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { RemoteHostInfo } from '@/service/types'

import PageSearch from '@/component/page-search.vue'
import PageState from '@/component/page-state.vue'

import HostEditModal from './widget/host-edit-modal.vue'

@Component({
    components: { HostEditModal, PageSearch, PageState }
})
class RemoteHosts extends Vue {
    portal = usePortal()
    @Ref readonly editModalRef!: InstanceType<typeof HostEditModal>

    // ─── 数据属性 ───
    hosts: RemoteHostInfo[] = []
    loading = false
    loadFailed = false
    searchText = ''

    // ─── 计算属性 ───
    // 按搜索词过滤后的主机
    get filteredHosts() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.hosts
        }
        return this.hosts.filter((h: RemoteHostInfo) =>
            (h.name || '').toLowerCase().includes(keyword) ||
            (h.addr || '').toLowerCase().includes(keyword) ||
            (h.user || '').toLowerCase().includes(keyword) ||
            (h.description || '').toLowerCase().includes(keyword)
        )
    }

    // ─── 方法 ───
    // 加载远程主机列表。
    async loadHosts() {
        if (this.loading) {
            return
        }
        this.loading = true
        this.loadFailed = false
        try {
            const res = await api.remoteHostList()
            this.hosts = res.payload || []
        } catch (error) {
            this.loadFailed = true
            throw error
        } finally {
            this.loading = false
        }
    }

    // 打开主机终端
    openTerminal(host: RemoteHostInfo) {
        this.$router.push({ name: host.protocol === 'rdp' ? 'rdp-client' : 'ssh-client', params: { id: host.id } })
    }

    // 确认后删除主机。
    handleDelete(host: RemoteHostInfo) {
        this.portal.showConfirm({
            title: this.$t('删除主机'),
            message: this.$t('确定要删除主机 <strong class="text-slate-900">{0}</strong> ({1}) 吗？', host.name, host.addr),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.remoteHostDelete(host.id)
                this.portal.showNotification('success', this.$t('主机删除成功'))
                this.loadHosts()
            }
        })
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadHosts()
    }
}

export default toNative(RemoteHosts)
</script>

<template>
  <!-- Toolbar -->
  <div class="page">
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="title-group">
          <div class="page-icon bg-teal-500">
            <i class="fas fa-server text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('主机连接') }}</h1>
            <p class="subtitle">SSH / SFTP / RDP</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="remote-hosts" :placeholder="$t('搜索主机、地址或用户名...')" focus-color="teal" type-to-search />
          <button class="btn btn-secondary" @click="loadHosts()">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
          <button v-if="portal.hasPerm('POST /api/remote/host')" class="btn btn-secondary" @click="editModalRef?.show(null, 'rdp')">
            <i class="fas fa-plus"></i>RDP
          </button>
          <button v-if="portal.hasPerm('POST /api/remote/host')" class="btn btn-emerald" @click="editModalRef?.show(null)">
            <i class="fas fa-plus"></i>SSH
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-teal-500">
            <i class="fas fa-server text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('主机连接') }}</h1>
            <p class="subtitle-truncate">SSH / SFTP / RDP</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadHosts()">
            <i class="fas fa-rotate text-sm"></i>
          </button>
          <button v-if="portal.hasPerm('POST /api/remote/host')" class="btn btn-secondary" @click="editModalRef?.show(null, 'rdp')">
            <i class="fas fa-plus"></i>RDP
          </button>
          <button v-if="portal.hasPerm('POST /api/remote/host')" class="btn btn-emerald" :title="$t('添加主机')" @click="editModalRef?.show(null)">
            <i class="fas fa-plus text-sm"></i>SSH
          </button>
        </div>
      </div>
    </div>

    <!-- 移动端搜索 -->
    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="remote-hosts" :placeholder="$t('搜索主机、地址或用户名...')" width-class="w-full" focus-color="teal" />
    </div>

    <!-- Loading -->
    <PageState v-if="loading" loading />

    <PageState v-else-if="loadFailed && hosts.length === 0" failed :retry="loadHosts" />

    <PageState v-else-if="filteredHosts.length === 0" icon="fa-server" :title="hosts.length === 0 ? $t('暂无主机连接') : $t('未找到匹配主机')" :description="hosts.length === 0 ? $t('点击右上角「添加主机」开始配置') : $t('尝试更换关键词或清空搜索条件')" />

    <template v-else>
      <!-- 桌面端表格 -->
      <div class="card-table card-table-desktop">
        <table class="data-table">
          <thead>
            <tr class="data-table-head">
              <th class="th">{{ $t('主机') }}</th>
              <th class="th">{{ $t('地址') }}</th>
              <th class="th">{{ $t('用户名') }}</th>
              <th class="th">{{ $t('认证方式') }}</th>
              <th class="th-actions">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="data-table-body">
            <tr v-for="host in filteredHosts" :key="host.id" class="data-table-row">
              <td class="td-resource">
                <div class="inline-info">
                  <div class="row-icon bg-teal-400">
                    <i class="fas fa-server text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ host.name }} · {{ host.protocol === 'rdp' ? 'RDP' : 'SSH' }}</span>
                    <span v-if="host.description" class="item-subtitle">{{ host.description }}</span>
                  </div>
                </div>
              </td>
              <td class="td">
                <code class="code-chip bg-slate-100 text-slate-600">{{ host.addr }}</code>
              </td>
              <td class="td-text">{{ host.protocol === 'rdp' ? '—' : host.user }}</td>
              <td class="td-text">
                <span v-if="host.credentialId" class="inline-flex items-center gap-1 text-xs text-purple-600 font-medium">
                  <i class="fas fa-id-card text-purple-400"></i>{{ host.credentialName || $t('已保存凭据') }}
                </span>
                <span v-else class="inline-flex items-center gap-1 text-xs text-slate-500">
                  <i class="fas fa-key text-slate-400"></i>{{ host.protocol === 'rdp' ? 'Windows' : $t('手动认证') }}
                </span>
              </td>
              <td class="td-actions">
                <div class="table-actions">
                  <button v-if="portal.hasPerm('GET /api/remote/host/:id') && (host.protocol !== 'rdp' || portal.hasPerm('GET /api/remote/rdp/:id'))" class="btn-icon btn-icon-teal" :title="$t(host.protocol === 'rdp' ? '远程桌面' : '打开 SSH/SFTP')" :aria-label="$t(host.protocol === 'rdp' ? '远程桌面' : '打开 SSH/SFTP')" @click="openTerminal(host)">
                    <i class="fas text-xs" :class="host.protocol === 'rdp' ? 'fa-desktop' : 'fa-terminal'"></i>
                  </button>
                  <button v-if="portal.hasPerm('PUT /api/remote/host/:id')" class="btn-icon btn-icon-blue" :title="$t('编辑')" :aria-label="$t('编辑')" @click="editModalRef?.show(host)">
                    <i class="fas fa-pen text-xs"></i>
                  </button>
                  <button v-if="portal.hasPerm('DELETE /api/remote/host/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" :aria-label="$t('删除')" @click="handleDelete(host)">
                    <i class="fas fa-trash text-xs"></i>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 移动端卡片 -->
      <div class="card-list-mobile">
        <div v-for="host in filteredHosts" :key="host.id" class="card-interactive">
          <div class="card-info">
            <div class="list-icon bg-teal-400">
              <i class="fas fa-server text-white text-base"></i>
            </div>
            <div class="min-w-0">
              <span class="item-title-sm">{{ host.name }} · {{ host.protocol === 'rdp' ? 'RDP' : 'SSH' }}</span>
              <span v-if="host.description" class="item-subtitle">{{ host.description }}</span>
            </div>
          </div>

          <div class="card-prop-start">
            <span class="prop-label-start">{{ $t('地址') }}</span>
            <code class="code-chip bg-slate-100 text-slate-600">{{ host.addr }}</code>
          </div>
          <div class="card-prop">
            <span class="prop-label">{{ $t('用户') }}</span>
            <span class="prop-value">{{ host.protocol === 'rdp' ? '—' : host.user }}</span>
          </div>
          <div class="card-prop">
            <span class="prop-label">{{ $t('认证') }}</span>
            <span class="prop-value">
              <span v-if="host.credentialId" class="text-purple-600 font-medium"><i class="fas fa-id-card text-purple-400 mr-1"></i>{{ host.credentialName || $t('已保存凭据') }}</span>
              <span v-else><i class="fas fa-key text-slate-400 mr-1"></i>{{ host.protocol === 'rdp' ? 'Windows' : $t('手动认证') }}</span>
            </span>
          </div>

          <div class="card-actions">
            <button v-if="portal.hasPerm('GET /api/remote/host/:id') && (host.protocol !== 'rdp' || portal.hasPerm('GET /api/remote/rdp/:id'))" class="btn-icon btn-icon-teal" :title="$t(host.protocol === 'rdp' ? '远程桌面' : '打开 SSH/SFTP')" @click="openTerminal(host)">
              <i class="fas text-xs" :class="host.protocol === 'rdp' ? 'fa-desktop' : 'fa-terminal'"></i><span class="text-xs ml-1">{{ $t(host.protocol === 'rdp' ? '远程桌面' : '打开 SSH/SFTP') }}</span>
            </button>
            <button v-if="portal.hasPerm('PUT /api/remote/host/:id')" class="btn-icon btn-icon-blue" :title="$t('编辑')" @click="editModalRef?.show(host)">
              <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span>
            </button>
            <button v-if="portal.hasPerm('DELETE /api/remote/host/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="handleDelete(host)">
              <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>

  <HostEditModal ref="editModalRef" @success="loadHosts" />
</template>
