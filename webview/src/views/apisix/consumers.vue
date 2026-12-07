<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixConsumer, ApisixRoute } from '@/service/types'

import { formatUnixDateTime } from '@/helper/format'

import PageSearch from '@/component/page-search.vue'

import ConsumerEditModal from './widget/consumer-edit-modal.vue'

@Component({
    components: { PageSearch, ConsumerEditModal }
})
class Consumers extends Vue {
    portal = usePortal()

    // ─── Refs ───
    @Ref readonly editModalRef!: InstanceType<typeof ConsumerEditModal>

    // ─── 数据属性 ───
    consumers: ApisixConsumer[] = []
    whitelist: ApisixRoute[] | null = null
    loading = false
    loadFailed = false
    searchText = ''
    private loadVersion = 0

    // ─── 计算属性 ───
    get filteredConsumers() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.consumers
        }
        return this.consumers.filter((c: ApisixConsumer) =>
            (c.username || '').toLowerCase().includes(keyword) ||
            (c.desc || '').toLowerCase().includes(keyword)
        )
    }

    get showWhitelist() {
        return this.whitelist !== null && this.portal.hasPerm('GET /api/apisix/whitelist')
    }

    // ─── 方法 ───
    async loadConsumers() {
        const version = ++this.loadVersion
        this.loading = true
        this.loadFailed = false
        this.whitelist = null

        const whitelist = this.portal.hasPerm('GET /api/apisix/whitelist')
            ? api.apisixWhitelistInspect().catch(() => null)
            : null
        const consumers = await api.apisixConsumerList().catch(() => null)
        if (version !== this.loadVersion) {
            return
        }
        this.consumers = consumers?.payload ?? []
        this.loadFailed = consumers === null
        this.loading = false

        const result = await whitelist
        if (version === this.loadVersion && result) {
            this.whitelist = result.payload ?? []
        }
    }

    getConsumerRoutes(username: string) {
        return (this.whitelist ?? []).filter(r => r.consumers?.includes(username)).map(r => r.name || r.id)
    }

    formatTs = formatUnixDateTime

    openCreateModal() {
        this.editModalRef?.show()
    }

    openEditModal(consumer: ApisixConsumer | null) {
        this.editModalRef?.show(consumer)
    }

    deleteConsumer(consumer: ApisixConsumer) {
        this.portal.showConfirm({
            title: this.$t('删除消费者'),
            message: this.$t('确定要删除消费者 <strong class="text-slate-900">{0}</strong> 吗？此操作不可恢复。', consumer.username),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.apisixConsumerDelete(consumer.username)
                this.portal.showNotification('success', this.$t('删除成功'))
                this.loadConsumers()
            }
        })
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadConsumers()
    }
}

export default toNative(Consumers)
</script>

<template>
  <!-- Toolbar -->
  <div class="page">
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-violet-500">
            <i class="fas fa-users text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('消费者') }}</h1>
            <p class="text-xs text-slate-500">{{ $t('管理 APISIX Consumer 及其认证凭据') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="apisix-consumers" :placeholder="$t('搜索消费者...')" focus-color="violet" type-to-search />
          <button class="btn btn-secondary" @click="loadConsumers()">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
          <button v-if="portal.hasPerm('POST /api/apisix/consumer')" class="btn btn-violet" @click="openCreateModal()">
            <i class="fas fa-plus"></i>{{ $t('新建消费者') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-violet-500">
            <i class="fas fa-users text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('消费者') }}</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('管理 Consumer 与凭据') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadConsumers()">
            <i class="fas fa-rotate text-sm"></i>
          </button>
          <button v-if="portal.hasPerm('POST /api/apisix/consumer')" class="btn btn-violet btn-square" :title="$t('新建消费者')" @click="openCreateModal()">
            <i class="fas fa-plus text-sm"></i>
          </button>
        </div>
      </div>
    </div>
    <!-- 移动端搜索栏 -->
    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="apisix-consumers" :placeholder="$t('搜索消费者...')" width-class="w-full" focus-color="violet" />
    </div>

    <!-- Loading -->
    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <div v-else-if="loadFailed" class="card-body">
      <div class="empty-state">
        <p class="text-sm text-slate-500">{{ $t('加载失败，请刷新重试') }}</p>
      </div>
    </div>

    <!-- 空状态 -->
    <div v-else-if="filteredConsumers.length === 0" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-users text-4xl text-slate-300"></i>
        </div>
        <p class="text-slate-600 font-medium mb-1">{{ consumers.length === 0 ? $t('暂无消费者') : $t('未找到匹配消费者') }}</p>
        <p v-if="consumers.length > 0" class="text-sm text-slate-400">{{ $t('尝试更换关键词或清空搜索条件') }}</p>
        <p v-else-if="portal.hasPerm('POST /api/apisix/consumer')" class="text-sm text-slate-400">{{ $t('点击「新建消费者」开始创建') }}</p>
      </div>
    </div>

    <!-- 消费者列表 -->
    <template v-else>
      <!-- 桌面端表格视图 -->
      <div class="card-table hidden md:block">
        <table class="w-full border-collapse">
          <thead>
            <tr class="bg-slate-100 border-b border-slate-200">
              <th class="th">{{ $t('名称') }}</th>
              <th class="th">{{ $t('插件配置') }}</th>
              <th v-if="showWhitelist" class="th">{{ $t('授权路由') }}</th>
              <th class="th">{{ $t('创建时间') }}</th>
              <th class="w-32 th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="consumer in filteredConsumers" :key="consumer.username" class="hover:bg-slate-50 transition-colors">
              <td class="px-4 py-3 max-w-[280px]">
                <div class="inline-info">
                  <div class="row-icon bg-violet-400">
                    <i class="fas fa-user text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ consumer.username }}</span>
                    <span v-if="consumer.desc" class="item-subtitle">{{ $t(consumer.desc) }}</span>
                  </div>
                </div>
              </td>
              <td class="px-4 py-3">
                <div v-if="Object.keys(consumer.plugins || {}).length > 0" class="flex flex-wrap gap-1">
                  <span v-for="(_, name) in consumer.plugins" :key="name" class="inline-flex items-center px-1.5 py-0.5 bg-blue-50 text-blue-700 rounded-lg text-xs">{{ name }}</span>
                </div>
                <span v-else class="text-xs text-slate-400">-</span>
              </td>
              <td v-if="showWhitelist" class="px-4 py-3">
                <div v-if="getConsumerRoutes(consumer.username).length > 0" class="flex flex-wrap gap-1">
                  <span v-for="name in getConsumerRoutes(consumer.username)" :key="name" class="inline-flex items-center px-1.5 py-0.5 bg-amber-50 text-amber-700 rounded-lg text-xs">{{ name }}</span>
                </div>
                <span v-else class="text-xs text-slate-400">-</span>
              </td>
              <td class="td-text whitespace-nowrap">
                {{ formatTs(consumer.create_time) }}
              </td>
              <td class="px-4 py-3">
                <div class="table-actions">
                  <button v-if="portal.hasPerm('PUT /api/apisix/consumer/:username')" class="btn-icon btn-icon-violet" :title="$t('编辑')" @click="openEditModal(consumer)">
                    <i class="fas fa-pen text-xs"></i>
                  </button>
                  <button v-if="portal.hasPerm('DELETE /api/apisix/consumer/:username')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="deleteConsumer(consumer)">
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
        <div v-for="consumer in filteredConsumers" :key="consumer.username" class="card-interactive">
          <!-- 顶部：消费者信息和图标 -->
          <div class="card-info-row">
            <div class="list-icon bg-violet-400 flex-shrink-0">
              <i class="fas fa-user text-white text-base"></i>
            </div>
            <div class="min-w-0">
              <span class="item-title-sm">{{ consumer.username }}</span>
              <span v-if="consumer.desc" class="item-subtitle">{{ $t(consumer.desc) }}</span>
            </div>
          </div>
          
          <!-- 中间：API Key和创建时间 -->
          <div class="card-prop-row">
            <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('创建') }}</span>
            <span class="text-xs text-slate-500">{{ formatTs(consumer.create_time) }}</span>
          </div>
          
          <div class="card-prop-row-start">
            <span class="prop-label-start">{{ $t('插件') }}</span>
            <div v-if="Object.keys(consumer.plugins || {}).length > 0" class="flex flex-wrap gap-1">
              <span v-for="(_, name) in consumer.plugins" :key="name" class="inline-flex items-center px-1.5 py-0.5 bg-blue-50 text-blue-700 rounded-lg text-xs">{{ name }}</span>
            </div>
            <span v-else class="text-xs text-slate-400">-</span>
          </div>

          <!-- 授权路由 -->
          <div v-if="showWhitelist" class="card-prop-row-start">
            <span class="prop-label-start">{{ $t('路由') }}</span>
            <div v-if="getConsumerRoutes(consumer.username).length > 0" class="flex flex-wrap gap-1">
              <span v-for="name in getConsumerRoutes(consumer.username)" :key="name" class="inline-flex items-center px-1.5 py-0.5 bg-amber-50 text-amber-700 rounded-lg text-xs">{{ name }}</span>
            </div>
            <span v-else class="text-xs text-slate-400">-</span>
          </div>
          
          <!-- 底部：操作按钮 -->
          <div class="card-actions">
            <button v-if="portal.hasPerm('PUT /api/apisix/consumer/:username')" class="btn-icon btn-icon-violet" :title="$t('编辑')" @click="openEditModal(consumer)">
              <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span>
            </button>
            <button v-if="portal.hasPerm('DELETE /api/apisix/consumer/:username')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="deleteConsumer(consumer)">
              <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>

  <ConsumerEditModal ref="editModalRef" @success="loadConsumers" />
</template>
