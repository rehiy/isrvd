<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixPluginConfig } from '@/service/types'

import { formatUnixDateTime } from '@/helper/format'

import PageSearch from '@/component/page-search.vue'
import PageState from '@/component/page-state.vue'

import PluginConfigEditModal from './widget/plugin-config-edit-modal.vue'

@Component({
    components: { PageSearch, PageState, PluginConfigEditModal }
})
class PluginConfigs extends Vue {
    portal = usePortal()

    @Ref readonly editModalRef!: InstanceType<typeof PluginConfigEditModal>

    configs: ApisixPluginConfig[] = []
    loading = false
    searchText = ''

    formatTs = formatUnixDateTime

    // 按搜索词过滤后的插件配置
    get filteredConfigs() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.configs
        }
        return this.configs.filter((config: ApisixPluginConfig) => {
            const plugins = this.getPluginNames(config).join(' ').toLowerCase()
            return (
                (config.id || '').toLowerCase().includes(keyword) ||
                (config.desc || '').toLowerCase().includes(keyword) ||
                plugins.includes(keyword)
            )
        })
    }

    // 按 ID 排序
    sortConfigs(data: ApisixPluginConfig[]) {
        data.sort((a: ApisixPluginConfig, b: ApisixPluginConfig) => (a.id || '').localeCompare(b.id || ''))
        return data
    }

    // 加载插件配置列表
    async loadConfigs() {
        this.loading = true
        try {
            this.configs = this.sortConfigs((await api.apisixPluginConfigList()).payload || [])
        } finally {
            this.loading = false
        }
    }

    // 插件配置中的插件名称
    getPluginNames(config: ApisixPluginConfig) {
        return Object.keys(config.plugins || {})
    }

    // 确认后删除插件配置。
    deleteConfig(config: ApisixPluginConfig) {
        const id = config.id
        if (!id) {
            return
        }
        this.portal.showConfirm({
            title: this.$t('删除插件配置'),
            message: this.$t('确定要删除插件配置 <strong class="text-slate-900">{0}</strong> 吗？仍被路由引用时 APISIX 可能拒绝删除。', id),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.apisixPluginConfigDelete(id)
                this.portal.showNotification('success', this.$t('删除成功'))
                this.loadConfigs()
            }
        })
    }

    mounted() {
        this.loadConfigs()
    }
}

export default toNative(PluginConfigs)
</script>

<template>
  <div class="page">
    <div class="page-toolbar">
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-rose-500">
            <i class="fas fa-puzzle-piece text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('插件配置') }}</h1>
            <p class="title-subtitle">{{ $t('管理可复用的插件集合，供路由引用') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="apisix-plugin-configs" :placeholder="$t('请输入搜索关键词...')" focus-color="rose" type-to-search />
          <button class="btn btn-secondary" @click="loadConfigs()">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
          <button v-if="portal.hasPerm('POST /api/apisix/plugin-config')" class="btn btn-rose" @click="editModalRef?.show()">
            <i class="fas fa-plus"></i>{{ $t('新建配置') }}
          </button>
        </div>
      </div>

      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-rose-500">
            <i class="fas fa-puzzle-piece text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('插件配置') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('管理可复用插件集合') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadConfigs()">
            <i class="fas fa-rotate text-sm"></i>
          </button>
          <button v-if="portal.hasPerm('POST /api/apisix/plugin-config')" class="btn btn-rose btn-square" :title="$t('新建配置')" @click="editModalRef?.show()">
            <i class="fas fa-plus text-sm"></i>
          </button>
        </div>
      </div>
    </div>

    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="apisix-plugin-configs" :placeholder="$t('请输入搜索关键词...')" width-class="w-full" focus-color="rose" />
    </div>

    <PageState v-if="loading" loading />

    <PageState v-else-if="filteredConfigs.length === 0" icon="fa-puzzle-piece" :title="configs.length === 0 ? $t('暂无插件配置') : $t('未找到匹配插件配置')" :description="configs.length === 0 ? $t('点击「新建配置」添加可复用 Plugin Config') : $t('尝试更换关键词或清空搜索条件')" />

    <template v-else>
      <div class="card-table card-table-desktop">
        <table class="data-table">
          <thead>
            <tr class="data-table-heading">
              <th class="th">{{ $t('配置') }}</th>
              <th class="th">{{ $t('插件') }}</th>
              <th class="th">{{ $t('创建时间') }}</th>
              <th class="w-32 th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="data-table-body">
            <tr v-for="config in filteredConfigs" :key="config.id" class="data-table-row">
              <td class="td-resource">
                <div class="inline-info">
                  <div class="row-icon bg-rose-400">
                    <i class="fas fa-puzzle-piece text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title font-mono">{{ config.id || '-' }}</span>
                    <span v-if="config.desc" class="item-subtitle">{{ config.desc }}</span>
                  </div>
                </div>
              </td>
              <td class="px-4 py-3">
                <div v-if="getPluginNames(config).length > 0" class="flex flex-wrap gap-1">
                  <span v-for="name in getPluginNames(config)" :key="name" class="badge-xs bg-rose-50 text-rose-700">{{ name }}</span>
                </div>
                <span v-else class="text-xs text-slate-400">{{ $t('未配置') }}</span>
              </td>
              <td class="td-text whitespace-nowrap">{{ formatTs(config.create_time) }}</td>
              <td class="px-4 py-3">
                <div class="table-actions">
                  <button v-if="portal.hasPerm('PUT /api/apisix/plugin-config/:id')" class="btn-icon btn-icon-rose" :title="$t('编辑')" :aria-label="$t('编辑')" @click="editModalRef?.show(config)">
                    <i class="fas fa-pen text-xs"></i>
                  </button>
                  <button v-if="portal.hasPerm('DELETE /api/apisix/plugin-config/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" :aria-label="$t('删除')" @click="deleteConfig(config)">
                    <i class="fas fa-trash text-xs"></i>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="card-list-mobile">
        <div v-for="config in filteredConfigs" :key="config.id" class="card-interactive">
          <div class="card-info-row">
            <div class="list-icon bg-rose-400">
              <i class="fas fa-puzzle-piece text-white text-base"></i>
            </div>
            <div class="min-w-0">
              <div class="item-title-sm font-mono">{{ config.id || '-' }}</div>
              <div v-if="config.desc" class="item-subtitle">{{ config.desc }}</div>
            </div>
          </div>

          <div class="card-prop-row-start">
            <span class="prop-label-start">{{ $t('插件') }}</span>
            <div v-if="getPluginNames(config).length > 0" class="flex flex-wrap gap-1">
              <span v-for="name in getPluginNames(config)" :key="name" class="badge-xs bg-rose-50 text-rose-700">{{ name }}</span>
            </div>
            <span v-else class="text-xs text-slate-400">{{ $t('未配置') }}</span>
          </div>
          <div class="card-prop-row">
            <span class="prop-label">{{ $t('创建') }}</span>
            <span class="text-xs text-slate-500">{{ formatTs(config.create_time) }}</span>
          </div>

          <div class="card-actions">
            <button v-if="portal.hasPerm('PUT /api/apisix/plugin-config/:id')" class="btn-icon btn-icon-rose" :title="$t('编辑')" @click="editModalRef?.show(config)">
              <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span>
            </button>
            <button v-if="portal.hasPerm('DELETE /api/apisix/plugin-config/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="deleteConfig(config)">
              <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>

  <PluginConfigEditModal ref="editModalRef" @success="loadConfigs" />
</template>
