<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerRegistryInfo } from '@/service/types'

import PageSearch from '@/component/page-search.vue'

import RegistryEditModal from './widget/registry-edit-modal.vue'

@Component({
    components: { PageSearch, RegistryEditModal }
})
class Registries extends Vue {
    portal = usePortal()
    @Ref readonly editModalRef!: InstanceType<typeof RegistryEditModal>

    // ─── 数据属性 ───
    daemonMirrors: string[] = []
    indexServerAddress = ''
    registries: DockerRegistryInfo[] = []
    loading = false
    loadFailed = false
    searchText = ''

    get filteredRegistries() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.registries
        }
        return this.registries.filter((registry: DockerRegistryInfo) =>
            (registry.name || '').toLowerCase().includes(keyword) ||
            (registry.url || '').toLowerCase().includes(keyword) ||
            (registry.username || '').toLowerCase().includes(keyword) ||
            (registry.description || '').toLowerCase().includes(keyword)
        )
    }

    get showDockerHub() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return true
        }
        const candidates = [
            'docker hub',
            'docker.io',
            'index.docker.io',
            'anonymous',
            this.$t('匿名'),
            this.indexServerAddress,
            ...this.daemonMirrors
        ]
        return candidates.some((value: string) => (value || '').toLowerCase().includes(keyword))
    }

    // ─── 方法 ───
    async loadDaemonInfo() {
        const res = await api.dockerInfo()
        const info = res.payload
        this.daemonMirrors = info?.registryMirrors || []
        this.indexServerAddress = info?.indexServerAddress || ''
    }

    async loadRegistries() {
        this.loading = true
        this.loadFailed = false
        try {
            const res = await api.dockerRegistryList()
            this.registries = res.payload ?? []
        } catch (error) {
            this.loadFailed = true
            throw error
        } finally {
            this.loading = false
        }
    }
    openCreateModal() {
        this.editModalRef?.show(null)
    }

    openEditModal(reg: DockerRegistryInfo) {
        this.editModalRef?.show(reg)
    }

    handleDelete(reg: DockerRegistryInfo) {
        this.portal.showConfirm({
            title: this.$t('删除镜像仓库'),
            message: this.$t('确定要删除仓库 <strong class="text-slate-900">{0}</strong> ({1}) 吗？', reg.name, reg.url),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.dockerRegistryDelete(reg.url)
                this.portal.showNotification('success', this.$t('仓库删除成功'))
                this.loadRegistries()
            }
        })
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadDaemonInfo()
        this.loadRegistries()
    }
}

export default toNative(Registries)
</script>

<template>
  <div>
    <!-- Toolbar Bar -->
    <div class="page">
      <div class="page-toolbar">
        <!-- 桌面端 -->
        <div class="toolbar-desktop">
          <div class="flex items-center gap-3">
            <div class="page-icon bg-purple-500">
              <i class="fas fa-warehouse text-white"></i>
            </div>
            <div>
              <h1 class="title-text">{{ $t('镜像仓库') }}</h1>
              <p class="text-xs text-slate-500">{{ $t('管理私有镜像仓库认证信息与镜像加速器') }}</p>
            </div>
          </div>
          <div class="action-group">
            <PageSearch v-model="searchText" search-key="docker-registries" :placeholder="$t('搜索仓库、地址或账号...')" focus-color="purple" type-to-search />
            <button class="btn btn-secondary" @click="loadRegistries()">
              <i class="fas fa-rotate"></i>{{ $t('刷新') }}
            </button>
            <button v-if="portal.hasPerm('POST /api/docker/registry')" class="btn btn-purple" @click="openCreateModal">
              <i class="fas fa-plus"></i>{{ $t('添加仓库') }}
            </button>
          </div>
        </div>
        <!-- 移动端 -->
        <div class="toolbar-mobile">
          <div class="title-group flex-1">
            <div class="page-icon bg-purple-500">
              <i class="fas fa-warehouse text-white"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ $t('镜像仓库') }}</h1>
              <p class="text-xs text-slate-500 truncate">{{ $t('管理仓库账号与加速器') }}</p>
            </div>
          </div>
          <div class="action-group-sm">
            <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadRegistries()">
              <i class="fas fa-rotate text-sm"></i>
            </button>
            <button v-if="portal.hasPerm('POST /api/docker/registry')" class="btn btn-purple btn-square" :title="$t('添加仓库')" @click="openCreateModal">
              <i class="fas fa-plus text-sm"></i>
            </button>
          </div>
        </div>
      </div>

      <div class="mobile-search">
        <PageSearch v-model="searchText" search-key="docker-registries" :placeholder="$t('搜索仓库、地址或账号...')" width-class="w-full" focus-color="purple" />
      </div>

      <!-- Loading -->
      <div v-if="loading" class="card-body">
        <div class="empty-state">
          <div class="spinner-lg"></div>
          <p class="text-slate-500">{{ $t('加载中...') }}</p>
        </div>
      </div>

      <div v-else-if="loadFailed && registries.length === 0" class="card-body">
        <div class="empty-state" role="status">
          <div class="empty-state-icon"><i class="fas fa-triangle-exclamation text-4xl text-amber-500" aria-hidden="true"></i></div>
          <p class="text-slate-600 font-medium mb-2">{{ $t('加载失败') }}</p>
          <button type="button" class="btn btn-secondary" @click="loadRegistries">{{ $t('重试') }}</button>
        </div>
      </div>

      <div v-else-if="!showDockerHub && filteredRegistries.length === 0" class="card-body">
        <div class="empty-state">
          <div class="empty-state-icon"><i class="fas fa-warehouse text-4xl text-slate-300" aria-hidden="true"></i></div>
          <p class="text-slate-600 font-medium mb-1">{{ registries.length === 0 ? $t('暂无镜像仓库') : $t('未找到匹配仓库') }}</p>
          <p class="text-sm text-slate-400">{{ registries.length === 0 ? $t('点击「新建仓库」创建私有镜像仓库') : $t('尝试更换关键词或清空搜索条件') }}</p>
        </div>
      </div>

      <!-- Registry Table -->
      <template v-else>
        <!-- 桌面端表格视图 -->
        <div class="card-table hidden md:block">
          <table class="w-full border-collapse">
            <thead>
              <tr class="bg-slate-100 border-b border-slate-200">
                <th class="th">{{ $t('名称') }}</th>
                <th class="th">{{ $t('地址') }}</th>
                <th class="w-28 th">{{ $t('认证') }}</th>
                <th class="w-28 th-right">{{ $t('操作') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100">
              <!-- Docker Hub 行（始终显示） -->
              <tr v-if="showDockerHub" class="hover:bg-slate-50 transition-colors">
                <td class="px-4 py-3 max-w-[280px]">
                  <div class="inline-info">
                    <div class="row-icon bg-purple-400">
                      <i class="fas fa-warehouse text-white text-sm"></i>
                    </div>
                    <div class="min-w-0">
                      <span class="item-title">Docker Hub</span>
                      <span class="item-subtitle">{{ $t('默认') }}</span>
                    </div>
                  </div>
                </td>
                <td class="px-4 py-3">
                  <div class="flex flex-col gap-1">
                    <code class="text-xs bg-slate-100 px-2 py-0.5 rounded self-start">{{ indexServerAddress || 'https://index.docker.io/v1/' }}</code>
                    <template v-if="daemonMirrors.length > 0">
                      <code v-for="mirror in daemonMirrors" :key="mirror" class="text-xs bg-slate-100 text-slate-700 px-2 py-0.5 rounded self-start inline-flex items-center gap-1">
                        <i class="fas fa-bolt text-sky-400 text-xs"></i>{{ mirror }}
                      </code>
                    </template>
                  </div>
                </td>
                <td class="td-text">
                  <i class="fas fa-lock-open text-slate-400 mr-1"></i>{{ $t('匿名') }}
                </td>
                <td class="px-4 py-3 text-right text-xs text-slate-400">—</td>
              </tr>
              <!-- 私有仓库行 -->
              <tr v-for="reg in filteredRegistries" :key="reg.url" class="hover:bg-slate-50 transition-colors">
                <td class="px-4 py-3 max-w-[280px]">
                  <div class="inline-info">
                    <div class="row-icon bg-purple-400">
                      <i class="fas fa-warehouse text-white text-sm"></i>
                    </div>
                    <div class="min-w-0">
                      <span class="item-title">{{ reg.name }}</span>
                      <span v-if="reg.description" class="item-subtitle">{{ reg.description }}</span>
                    </div>
                  </div>
                </td>
                <td class="px-4 py-3"><code class="text-xs bg-slate-100 px-2 py-0.5 rounded">{{ reg.url }}</code></td>
                <td class="td-text">
                  <template v-if="reg.username">
                    <i class="fas fa-user text-slate-400 mr-1"></i>{{ reg.username }}
                  </template>
                  <template v-else>
                    <i class="fas fa-lock-open text-slate-400 mr-1"></i>{{ $t('匿名') }}
                  </template>
                </td>
                <td class="px-4 py-3">
                  <div class="table-actions">
                    <button v-if="portal.hasPerm('PUT /api/docker/registry')" class="btn-icon btn-icon-blue" :title="$t('编辑')" @click="openEditModal(reg)">
                      <i class="fas fa-pen text-xs"></i>
                    </button>
                    <button v-if="portal.hasPerm('DELETE /api/docker/registry')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="handleDelete(reg)">
                      <i class="fas fa-trash text-xs"></i>
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- 移动端卡片视图 -->
        <div class="card-body md:hidden space-y-3">
          <!-- Docker Hub 卡片 -->
          <div v-if="showDockerHub" class="card-interactive">
            <div class="flex items-center justify-between mb-3">
              <div class="title-group flex-1">
                <div class="list-icon bg-purple-400">
                  <i class="fas fa-warehouse text-white text-base"></i>
                </div>
                <div class="min-w-0">
                  <span class="item-title-sm">Docker Hub</span>
                  <span class="item-subtitle">{{ $t('默认') }}</span>
                </div>
              </div>
            </div>

            <div class="card-prop-row-start">
              <span class="prop-label-start">{{ $t('地址') }}</span>
              <code class="text-xs bg-slate-100 text-slate-600 px-1.5 py-0.5 rounded break-all">{{ indexServerAddress || 'https://index.docker.io/v1/' }}</code>
            </div>
            <template v-if="daemonMirrors.length > 0">
              <div v-for="mirror in daemonMirrors" :key="mirror" class="card-prop-row">
                <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('加速') }}</span>
                <code class="text-xs bg-slate-100 text-slate-700 px-1.5 py-0.5 rounded truncate flex items-center gap-1">
                  <i class="fas fa-bolt text-sky-400 text-xs"></i>{{ mirror }}
                </code>
              </div>
            </template>
            <div class="card-prop-row">
              <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('认证') }}</span>
              <span class="text-xs text-slate-500"><i class="fas fa-lock-open text-slate-400 mr-1"></i>{{ $t('匿名') }}</span>
            </div>
          </div>

          <!-- 私有仓库卡片 -->
          <div v-for="reg in filteredRegistries" :key="reg.url" class="card-interactive">
            <div class="flex items-center justify-between mb-3">
              <div class="title-group flex-1">
                <div class="list-icon bg-purple-400">
                  <i class="fas fa-warehouse text-white text-base"></i>
                </div>
                <div class="min-w-0">
                  <span class="item-title-sm">{{ reg.name }}</span>
                  <span v-if="reg.description" class="item-subtitle">{{ reg.description }}</span>
                </div>
              </div>
            </div>

            <div class="card-prop-row-start">
              <span class="prop-label-start">{{ $t('地址') }}</span>
              <code class="text-xs bg-slate-100 text-slate-600 px-1.5 py-0.5 rounded truncate">{{ reg.url }}</code>
            </div>
            <div class="card-prop-row">
              <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('认证') }}</span>
              <span class="text-xs text-slate-500">
                <template v-if="reg.username"><i class="fas fa-user text-slate-400 mr-1"></i>{{ reg.username }}</template>
                <template v-else><i class="fas fa-lock-open text-slate-400 mr-1"></i>{{ $t('匿名') }}</template>
              </span>
            </div>

            <!-- 底部：操作按钮 -->
            <div class="card-actions">
              <button v-if="portal.hasPerm('PUT /api/docker/registry')" class="btn-icon btn-icon-blue" :title="$t('编辑')" @click="openEditModal(reg)">
                <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span>
              </button>
              <button v-if="portal.hasPerm('DELETE /api/docker/registry')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="handleDelete(reg)">
                <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
              </button>
            </div>
          </div>
        </div>
      </template>
    </div>

    <RegistryEditModal ref="editModalRef" @success="loadRegistries" />
  </div>
</template>
