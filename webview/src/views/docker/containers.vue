<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo } from '@/service/types'
import { COMPOSE_PROJECT_LABEL, COMPOSE_SERVICE_LABEL } from '@/service/types/docker'

import { containerStateTextClass } from '@/helper/docker'
import { formatTime } from '@/helper/format'

import PageSearch from '@/component/page-search.vue'

import ContainerCreateModal from './widget/container-create-modal.vue'
import ContainerEditModal from './widget/container-edit-modal.vue'

@Component({
    components: { PageSearch, ContainerCreateModal, ContainerEditModal }
})
class Containers extends Vue {
    portal = usePortal()
    containerStateTextClass = containerStateTextClass

    // ─── Refs ───
    @Ref readonly containerCreateModalRef!: InstanceType<typeof ContainerCreateModal>
    @Ref readonly containerEditModalRef!: InstanceType<typeof ContainerEditModal>

    // ─── 数据属性 ───
    containers: DockerContainerInfo[] = []
    loading = false
    showAll = false
    searchText = ''

    get filteredContainers() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.containers
        }
        return this.containers.filter((container: DockerContainerInfo) => {
            const ports = container.ports?.join(' ') || ''
            return (
                (container.name || '').toLowerCase().includes(keyword) ||
                container.id.toLowerCase().includes(keyword) ||
                (container.image || '').toLowerCase().includes(keyword) ||
                (container.labels?.[COMPOSE_PROJECT_LABEL] || '').toLowerCase().includes(keyword) ||
                (container.labels?.[COMPOSE_SERVICE_LABEL] || '').toLowerCase().includes(keyword) ||
                (container.state || '').toLowerCase().includes(keyword) ||
                (container.status || '').toLowerCase().includes(keyword) ||
                ports.toLowerCase().includes(keyword)
            )
        })
    }

    readonly actionConfigs: Record<string, { icon: string; iconColor: string; title: string; confirmText: string; danger?: boolean }> = {
        start: { icon: 'fa-play', iconColor: 'emerald', title: '启动容器', confirmText: '启动' },
        stop: { icon: 'fa-stop', iconColor: 'amber', title: '停止容器', confirmText: '停止' },
        restart: { icon: 'fa-rotate', iconColor: 'blue', title: '重启容器', confirmText: '重启' },
        remove: { icon: 'fa-trash', iconColor: 'red', title: '删除容器', confirmText: '删除', danger: true },
        pause: { icon: 'fa-pause', iconColor: 'amber', title: '暂停容器', confirmText: '暂停' },
        unpause: { icon: 'fa-play', iconColor: 'emerald', title: '恢复容器', confirmText: '恢复' }
    }

    // ─── 方法 ───
    async loadContainers() {
        this.loading = true
        try {
            const res = await api.dockerContainerList(this.showAll)
            this.containers = res.payload || []
        } finally {
            this.loading = false
        }
    }

    handleContainerAction(container: DockerContainerInfo, action: string) {
        const config = this.actionConfigs[action]
        if (!config) {
            return
        }
        // 获取显示名称：优先名称，其次短 ID
        const displayName = container.name || container.id.substring(0, 12)
        this.portal.showConfirm({
            title: this.$t(config.title),
            message: this.$t('确定要{0}容器 <strong class="text-slate-900">{1}</strong> 吗？', this.$t(config.confirmText), displayName),
            icon: config.icon,
            iconColor: config.iconColor,
            confirmText: this.$t('确认{0}', this.$t(config.confirmText)),
            danger: config.danger,
            onConfirm: async () => {
                await api.dockerContainerAction(container.id, action)
                this.portal.showNotification('success', this.$t('容器 {0} 成功', this.$t(config.confirmText)))
                this.loadContainers()
            }
        })
    }

    createContainerModal() {
        this.containerCreateModalRef?.show()
    }

    formatImageName(image: string) {
        if (!image) {
            return ''
        }
        // 去掉 registry host（含端口）前缀，只保留 name:tag 部分
        return image.replace(/^[^/]+\.[^/]+\//, '').replace(/^[^/]+:[0-9]+\//, '')
    }

    isCompose(container: DockerContainerInfo) {
        return !!container.labels?.[COMPOSE_PROJECT_LABEL]
    }

    composeBadgeTitle(container: DockerContainerInfo) {
        const project = container.labels?.[COMPOSE_PROJECT_LABEL]
        if (!project) {
            return ''
        }
        const service = container.labels?.[COMPOSE_SERVICE_LABEL]
        return `Compose: ${project}${service ? ` / ${service}` : ''}`
    }

    composeEditTitle(container: DockerContainerInfo) {
        return container.isSwarm
            ? this.$t('由 Swarm 管理，不支持直接编辑')
            : (this.isCompose(container) ? this.$t('编辑 Compose 项目配置') : this.$t('编辑配置'))
    }

    formatTime = formatTime

    // ─── 生命周期 ───
    mounted() {
        this.loadContainers()
    }
}

export default toNative(Containers)
</script>

<template>
  <div>
    <!-- Toolbar Bar -->
    <div class="page">
      <div class="page-toolbar">
        <!-- 桌面端 -->
        <div class="toolbar-desktop flex-wrap gap-3">
          <div class="flex items-center gap-3">
            <div class="page-icon bg-emerald-500">
              <i class="fas fa-cube text-white"></i>
            </div>
            <div>
              <h1 class="title-text">{{ $t('容器') }}</h1>
              <p class="text-xs text-slate-500">{{ $t('管理 Docker 容器的生命周期与运行状态') }}</p>
            </div>
          </div>
          <div class="action-group max-w-full flex-wrap">
            <PageSearch v-model="searchText" search-key="docker-containers" :placeholder="$t('搜索容器、镜像或端口...')" focus-color="emerald" type-to-search />
            <div class="tab-group">
              <button :class="['tab-btn', !showAll ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="showAll = false; loadContainers()">
                <i class="fas fa-play"></i><span>{{ $t('运行中') }}</span>
              </button>
              <button :class="['tab-btn', showAll ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="showAll = true; loadContainers()">
                <i class="fas fa-layer-group"></i><span>{{ $t('全部') }}</span>
              </button>
            </div>
            <button class="btn btn-secondary" @click="loadContainers()">
              <i class="fas fa-rotate"></i>{{ $t('刷新') }}
            </button>
            <button v-if="portal.hasPerm('POST /api/docker/container')" class="btn btn-emerald" @click="createContainerModal()">
              <i class="fas fa-plus"></i>{{ $t('新建容器') }}
            </button>
          </div>
        </div>
        <!-- 移动端 -->
        <div class="block md:hidden">
          <div class="flex items-center justify-between mb-3">
            <div class="title-group flex-1">
              <div class="page-icon bg-emerald-500">
                <i class="fas fa-cube text-white"></i>
              </div>
              <div class="min-w-0">
                <h1 class="title-text">{{ $t('容器') }}</h1>
                <p class="text-xs text-slate-500 truncate">{{ $t('管理容器生命周期') }}</p>
              </div>
            </div>
            <div class="action-group-sm">
              <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadContainers()">
                <i class="fas fa-rotate text-sm"></i>
              </button>
              <button v-if="portal.hasPerm('POST /api/docker/container')" class="btn btn-emerald btn-square" :title="$t('新建容器')" @click="createContainerModal()">
                <i class="fas fa-plus text-sm"></i>
              </button>
            </div>
          </div>
          <div class="tab-group justify-center mt-3">
            <button :class="['tab-btn', !showAll ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="showAll = false; loadContainers()">
              <i class="fas fa-play"></i><span>{{ $t('运行中') }}</span>
            </button>
            <button :class="['tab-btn', showAll ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="showAll = true; loadContainers()">
              <i class="fas fa-layer-group"></i><span>{{ $t('全部') }}</span>
            </button>
          </div>
        </div>
      </div>
      <div class="mobile-search">
        <PageSearch v-model="searchText" search-key="docker-containers" :placeholder="$t('搜索容器、镜像或端口...')" width-class="w-full" focus-color="emerald" />
      </div>
      <!-- Loading -->
      <div v-if="loading" class="card-body">
        <div class="empty-state">
          <div class="spinner-lg"></div>
          <p class="text-slate-500">{{ $t('加载中...') }}</p>
        </div>
      </div>

      <div v-else-if="filteredContainers.length === 0" class="card-body">
        <div class="empty-state">
          <div class="empty-state-icon">
            <i class="fab fa-docker text-4xl text-slate-300"></i>
          </div>
          <p class="text-slate-600 font-medium mb-1">{{ containers.length === 0 ? $t('暂无容器') : $t('未找到匹配容器') }}</p>
          <p class="text-sm text-slate-400">{{ containers.length === 0 ? $t('点击「新建容器」开始创建') : $t('尝试更换关键词或清空搜索条件') }}</p>
        </div>
      </div>

      <!-- Container List -->
      <template v-else>
        <!-- 桌面端表格视图 -->
        <div class="card-table hidden md:block">
          <table class="w-full border-collapse">
            <thead>
              <tr class="bg-slate-100 border-b border-slate-200">
                <th class="th">{{ $t('名称') }}</th>
                <th class="w-40 th">{{ $t('状态') }}</th>
                <th class="w-48 th">{{ $t('端口') }}</th>
                <th class="w-28 th">{{ $t('创建时间') }}</th>
                <th class="w-48 th-right">{{ $t('操作') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100">
              <tr v-for="ct in filteredContainers" :key="ct.id" class="hover:bg-slate-50 transition-colors">
                <td class="px-4 py-3 max-w-[280px]">
                  <div class="inline-info">
                    <div :class="['row-icon', ct.state === 'running' ? 'bg-emerald-400' : 'bg-slate-400']">
                      <i class="fas fa-cube text-white text-sm"></i>
                    </div>
                    <div class="min-w-0">
                      <router-link v-if="portal.hasPerm('GET /api/docker/container/:id')" :to="'/docker/container/' + ct.id" class="font-medium text-slate-800 hover:text-emerald-600 transition-colors truncate block" :title="ct.name || ct.id">{{ ct.name || ct.id }}</router-link>
                      <span v-else class="item-title" :title="ct.name || ct.id">{{ ct.name || ct.id }}</span>
                      <code class="text-xs text-slate-400 truncate block min-w-0 mt-0.5" :title="ct.image">{{ formatImageName(ct.image) }}</code>
                    </div>
                  </div>
                </td>
                <td class="px-4 py-3">
                  <div class="flex flex-wrap gap-1">
                    <span class="text-sm" :class="containerStateTextClass(ct.state)" :title="ct.status">{{ ct.state }}</span>
                    <span v-if="isCompose(ct)" class="badge badge-warning" :title="composeBadgeTitle(ct)">Compose</span>
                  </div>
                </td>
                <td class="px-4 py-3 font-mono text-xs text-slate-600">
                  <template v-if="ct.ports && ct.ports.length > 0">
                    <div v-for="port in ct.ports" :key="port">{{ port }}</div>
                  </template>
                  <template v-else><span class="text-slate-400">-</span></template>
                </td>
                <td class="td-text whitespace-nowrap">{{ formatTime(new Date(ct.created * 1000).toISOString()) }}</td>
                <td class="px-4 py-3">
                  <div class="table-actions">
                    <button v-if="portal.hasPerm('GET /api/docker/container/:id')" class="btn-icon btn-icon-slate" :title="$t('详情')" @click="$router.push({ path: '/docker/container/' + ct.id })">
                      <i class="fas fa-circle-info text-xs"></i>
                    </button>
                    <button v-if="portal.hasPerm('GET /api/docker/container/:id/logs')" class="btn-icon btn-icon-slate" :title="$t('日志')" @click="$router.push({ path: '/docker/container/' + ct.id + '/logs' })">
                      <i class="fas fa-file-lines text-xs"></i>
                    </button>
                    <button v-if="ct.state === 'running' && portal.hasPerm('GET /api/docker/container/:id/stats')" class="btn-icon btn-icon-indigo" :title="$t('性能')" @click="$router.push({ path: '/docker/container/' + ct.id + '/stats', query: { name: ct.name } })">
                      <i class="fas fa-chart-line text-xs"></i>
                    </button>
                    <button v-if="ct.state === 'running' && portal.hasPerm('GET /api/docker/container/:id/exec')" class="btn-icon btn-icon-teal" :title="$t('登录终端')" @click="$router.push({ path: '/docker/container/' + ct.id + '/exec' })">
                      <i class="fas fa-terminal text-xs"></i>
                    </button>
                    <button v-if="ct.state !== 'running' && portal.hasPerm('POST /api/docker/container/:id/action')" class="btn-icon btn-icon-emerald" :title="$t('启动')" @click="handleContainerAction(ct, 'start')">
                      <i class="fas fa-play text-xs"></i>
                    </button>
                    <button v-if="!ct.isSelf && ct.state === 'running' && portal.hasPerm('POST /api/docker/container/:id/action')" class="btn-icon btn-icon-blue" :title="$t('重启')" @click="handleContainerAction(ct, 'restart')">
                      <i class="fas fa-rotate text-xs"></i>
                    </button>
                    <button v-if="!ct.isSelf && ct.state === 'running' && portal.hasPerm('POST /api/docker/container/:id/action')" class="btn-icon btn-icon-amber" :title="$t('停止')" @click="handleContainerAction(ct, 'stop')">
                      <i class="fas fa-stop text-xs"></i>
                    </button>
                    <button v-if="!ct.isSelf && portal.hasPerm('GET /api/compose/docker/:name') && portal.hasPerm('PUT /api/compose/docker/:name')" :disabled="ct.isSwarm" :class="['btn-icon', ct.isSwarm ? 'text-slate-300 cursor-not-allowed' : 'btn-icon-blue']" :title="composeEditTitle(ct)" @click="!ct.isSwarm && containerEditModalRef?.show(ct)">
                      <i class="fas fa-pen text-xs"></i>
                    </button>
                    <button v-if="!ct.isSelf && portal.hasPerm('POST /api/docker/container/:id/action')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="handleContainerAction(ct, 'remove')">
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
          <div v-for="ct in filteredContainers" :key="ct.id" class="card-interactive">
            <!-- 顶部：名称和状态 -->
            <div class="card-info-row">
              <div :class="['list-icon', ct.state === 'running' ? 'bg-emerald-400' : 'bg-slate-400']">
                <i class="fas fa-cube text-white text-base"></i>
              </div>
              <div class="min-w-0">
                <router-link v-if="portal.hasPerm('GET /api/docker/container/:id')" :to="'/docker/container/' + ct.id" class="font-medium text-slate-800 hover:text-emerald-600 transition-colors text-sm truncate block" :title="ct.name || ct.id">{{ ct.name || ct.id }}</router-link>
                <span v-else class="item-title-sm" :title="ct.name || ct.id">{{ ct.name || ct.id }}</span>
                <code class="text-xs text-slate-400 truncate block min-w-0 mt-0.5" :title="ct.image">{{ formatImageName(ct.image) }}</code>
              </div>
            </div>

            <!-- 状态 -->
            <div class="flex items-center gap-1 flex-wrap mb-3">
              <span class="text-sm" :class="containerStateTextClass(ct.state)" :title="ct.status">{{ ct.state }}</span>
              <span v-if="isCompose(ct)" class="badge badge-warning" :title="composeBadgeTitle(ct)">Compose</span>
            </div>
            <!-- 创建时间 -->
            <div class="card-prop-row">
              <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('创建时间') }}</span>
              <span class="text-xs text-slate-500">{{ formatTime(new Date(ct.created * 1000).toISOString()) }}</span>
            </div>

            <!-- 端口信息 -->
            <div v-if="ct.ports && ct.ports.length > 0" class="card-prop-row-start">
              <span class="prop-label-start">{{ $t('端口') }}</span>
              <div class="flex flex-wrap gap-1">
                <code v-for="port in ct.ports" :key="port" class="inline-flex items-center px-1.5 py-0.5 rounded-lg text-xs font-mono bg-slate-100 text-slate-600">{{ port }}</code>
              </div>
            </div>

            <!-- 底部：操作按钮 -->
            <div class="card-actions">
              <button v-if="portal.hasPerm('GET /api/docker/container/:id')" class="btn-icon btn-icon-slate" :title="$t('详情')" @click="$router.push({ path: '/docker/container/' + ct.id })">
                <i class="fas fa-circle-info text-xs"></i><span class="text-xs ml-1">{{ $t('详情') }}</span>
              </button>
              <button v-if="portal.hasPerm('GET /api/docker/container/:id/logs')" class="btn-icon btn-icon-slate" :title="$t('日志')" @click="$router.push({ path: '/docker/container/' + ct.id + '/logs' })">
                <i class="fas fa-file-lines text-xs"></i><span class="text-xs ml-1">{{ $t('日志') }}</span>
              </button>
              <button v-if="ct.state === 'running' && portal.hasPerm('GET /api/docker/container/:id/stats')" class="btn-icon btn-icon-indigo" :title="$t('性能')" @click="$router.push({ path: '/docker/container/' + ct.id + '/stats', query: { name: ct.name } })">
                <i class="fas fa-chart-line text-xs"></i><span class="text-xs ml-1">{{ $t('性能') }}</span>
              </button>
              <button v-if="ct.state === 'running' && portal.hasPerm('GET /api/docker/container/:id/exec')" class="btn-icon btn-icon-teal" :title="$t('终端')" @click="$router.push({ path: '/docker/container/' + ct.id + '/exec' })">
                <i class="fas fa-terminal text-xs"></i><span class="text-xs ml-1">{{ $t('终端') }}</span>
              </button>
              <button v-if="ct.state !== 'running' && portal.hasPerm('POST /api/docker/container/:id/action')" class="btn-icon btn-icon-emerald" :title="$t('启动')" @click="handleContainerAction(ct, 'start')">
                <i class="fas fa-play text-xs"></i><span class="text-xs ml-1">{{ $t('启动') }}</span>
              </button>
              <button v-if="!ct.isSelf && ct.state === 'running' && portal.hasPerm('POST /api/docker/container/:id/action')" class="btn-icon btn-icon-blue" :title="$t('重启')" @click="handleContainerAction(ct, 'restart')">
                <i class="fas fa-rotate text-xs"></i><span class="text-xs ml-1">{{ $t('重启') }}</span>
              </button>
              <button v-if="!ct.isSelf && ct.state === 'running' && portal.hasPerm('POST /api/docker/container/:id/action')" class="btn-icon btn-icon-amber" :title="$t('停止')" @click="handleContainerAction(ct, 'stop')">
                <i class="fas fa-stop text-xs"></i><span class="text-xs ml-1">{{ $t('停止') }}</span>
              </button>
              <button v-if="!ct.isSelf && portal.hasPerm('GET /api/compose/docker/:name') && portal.hasPerm('PUT /api/compose/docker/:name')" :disabled="ct.isSwarm" :class="['btn-icon', ct.isSwarm ? 'text-slate-300 cursor-not-allowed' : 'btn-icon-blue']" :title="composeEditTitle(ct)" @click="!ct.isSwarm && containerEditModalRef?.show(ct)">
                <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span>
              </button>
              <button v-if="!ct.isSelf && portal.hasPerm('POST /api/docker/container/:id/action')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="handleContainerAction(ct, 'remove')">
                <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
              </button>
            </div>
          </div>
        </div>
      </template>
    </div>

    <ContainerCreateModal ref="containerCreateModalRef" @success="loadContainers" />
    <ContainerEditModal ref="containerEditModalRef" @success="loadContainers" />
  </div>
</template>
