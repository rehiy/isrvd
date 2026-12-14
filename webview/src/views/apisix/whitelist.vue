<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixRoute } from '@/service/types'

import BaseModal from '@/component/modal.vue'
import PageSearch from '@/component/page-search.vue'

import WhitelistEditModal from './widget/whitelist-edit-modal.vue'

interface AddUserState {
    open: boolean
    loading: boolean
    route: ApisixRoute | null
    newUsername: string
    newKey: string
}

@Component({
    components: { BaseModal, PageSearch, WhitelistEditModal }
})
class Whitelist extends Vue {
    portal = usePortal()

    @Ref readonly editModalRef!: InstanceType<typeof WhitelistEditModal>

    whitelist: ApisixRoute[] = []
    loading = false
    searchText = ''

    addUser: AddUserState = {
        open: false,
        loading: false,
        route: null,
        newUsername: '',
        newKey: '',
    }

    get filteredWhitelist() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.whitelist
        }
        return this.whitelist.filter((r: ApisixRoute) =>
            (r.name || '').toLowerCase().includes(keyword) ||
            (r.id || '').toLowerCase().includes(keyword) ||
            (r.consumers || []).some((c: string) => c.toLowerCase().includes(keyword))
        )
    }

    async loadWhitelist() {
        this.loading = true
        try {
            this.whitelist = (await api.apisixWhitelistInspect()).payload || []
        } finally {
            this.loading = false
        }
    }

    getRouteUri(r: ApisixRoute) {
        return r.uris?.length ? r.uris.join(', ') : (r.uri || '-')
    }

    getRouteHost(r: ApisixRoute) {
        return r.hosts?.length ? r.hosts.join(', ') : (r.host || '*')
    }

    get canCreateWhitelist() {
        return this.portal.hasPerm('POST /api/apisix/whitelist') && this.portal.hasPerm('GET /api/apisix/routes')
    }

    openCreateModal() {
        if (this.canCreateWhitelist) {
            this.editModalRef?.show()
        }
    }

    openEditModal(route: ApisixRoute) {
        this.editModalRef?.show(route)
    }

    openAddUserModal(route: ApisixRoute) {
        Object.assign(this.addUser, {
            open: true,
            loading: false,
            route,
            newUsername: '',
            newKey: '',
        })
    }

    async handleAddUser() {
        const route = this.addUser.route
        if (!route?.id || this.addUser.loading) {
            return
        }

        const username = this.addUser.newUsername.trim()
        const key = this.addUser.newKey.trim()
        if (!username) {
            return this.portal.showNotification('error', this.$t('请输入用户名'))
        }
        if (!key) {
            return this.portal.showNotification('error', this.$t('请输入 key-auth key'))
        }
        if ((route.consumers || []).includes(username)) {
            return this.portal.showNotification('error', this.$t('用户 "{0}" 已在授权列表中', username))
        }

        const routeKeyAuth = (route.plugins?.['key-auth'] as Record<string, unknown>) || {}
        const keyAuthConfig = {
            header: (routeKeyAuth.header as string) || 'token',
            query: (routeKeyAuth.query as string) || undefined,
            hide_credentials: (routeKeyAuth.hide_credentials as boolean) || false,
        }

        this.addUser.loading = true
        try {
            await api.apisixWhitelistUserCreate({ route_id: route.id, username, key, key_auth: keyAuthConfig })
            this.portal.showNotification('success', this.$t('用户 "{0}" 已创建并加入授权列表', username))
            this.addUser.open = false
            this.loadWhitelist()
        } finally {
            this.addUser.loading = false
        }
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadWhitelist()
    }
}

export default toNative(Whitelist)
</script>

<template>
  <div class="page">
    <!-- Toolbar -->
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-amber-500">
            <i class="fas fa-shield-halved text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('访问授权') }}</h1>
            <p class="text-xs text-slate-500">{{ $t('配置路由级别的 Consumer 访问授权') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="apisix-whitelist" :placeholder="$t('搜索路由或用户...')" focus-color="amber" type-to-search />
          <button class="btn btn-secondary" @click="loadWhitelist()">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
          <button v-if="canCreateWhitelist" class="btn btn-amber" @click="openCreateModal()">
            <i class="fas fa-plus"></i>{{ $t('配置授权') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-amber-500">
            <i class="fas fa-shield-halved text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('访问授权') }}</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('路由级 Consumer 访问授权') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadWhitelist()">
            <i class="fas fa-rotate text-sm"></i>
          </button>
          <button v-if="canCreateWhitelist" class="btn btn-amber btn-square" :title="$t('配置授权')" @click="openCreateModal()">
            <i class="fas fa-plus text-sm"></i>
          </button>
        </div>
      </div>
    </div>

    <!-- 移动端搜索 -->
    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="apisix-whitelist" :placeholder="$t('搜索路由或用户...')" width-class="w-full" focus-color="amber" />
    </div>

    <!-- Loading -->
    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <!-- Empty -->
    <div v-else-if="filteredWhitelist.length === 0" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-shield-halved text-4xl text-slate-300"></i>
        </div>
        <p class="text-slate-600 font-medium mb-1">{{ whitelist.length === 0 ? $t('暂无访问授权数据') : $t('未找到匹配的访问授权') }}</p>
        <p class="text-sm text-slate-400">{{ whitelist.length === 0 ? $t('配置路由的 Consumer 访问授权后将在此显示') : $t('尝试更换关键词或清空搜索条件') }}</p>
      </div>
    </div>

    <!-- 列表 -->
    <template v-else>
      <!-- 桌面端表格 -->
      <div class="card-table hidden md:block">
        <table class="w-full border-collapse">
          <thead>
            <tr class="bg-slate-100 border-b border-slate-200">
              <th class="th">{{ $t('路由') }}</th>
              <th class="th">{{ $t('描述') }}</th>
              <th class="th">{{ $t('授权用户') }}</th>
              <th class="w-24 th-right">{{ $t('用户数') }}</th>
              <th class="w-24 th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="route in filteredWhitelist" :key="route.id" class="hover:bg-slate-50 transition-colors">
              <td class="px-4 py-3 max-w-[280px]">
                <div class="inline-info">
                  <div class="row-icon bg-amber-400">
                    <i class="fas fa-shield-halved text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ getRouteUri(route) }}</span>
                    <span class="item-subtitle">{{ getRouteHost(route) }}</span>
                  </div>
                </div>
              </td>
              <td class="td-text">{{ route.name || route.id }}</td>
              <td class="px-4 py-3">
                <div class="flex flex-wrap gap-1.5">
                  <span v-for="consumer in (route.consumers || [])" :key="consumer" class="inline-flex items-center gap-1.5 px-2 py-0.5 bg-amber-50 text-amber-800 rounded-lg text-xs group">
                    <i class="fas fa-user text-amber-500 text-[10px]"></i>
                    <span class="break-all">{{ consumer }}</span>
                  </span>
                </div>
              </td>
              <td class="td-text text-right">{{ (route.consumers || []).length }}</td>
              <td class="px-4 py-3">
                <div class="table-actions">
                  <button
                    v-if="portal.hasPerm('POST /api/apisix/whitelist')"
                    class="btn-icon btn-icon-blue"
                    :title="$t('编辑授权')"
                    @click="openEditModal(route)"
                  >
                    <i class="fas fa-pen text-xs"></i>
                  </button>
                  <button
                    v-if="portal.hasPerm('POST /api/apisix/whitelist/user')"
                    class="btn-icon btn-icon-amber"
                    :title="$t('新建用户')"
                    @click="openAddUserModal(route)"
                  >
                    <i class="fas fa-user-plus text-xs"></i>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 移动端卡片 -->
      <div class="card-body md:hidden space-y-3">
        <div v-for="route in filteredWhitelist" :key="route.id" class="card-interactive">
          <div class="card-info-row">
            <div class="list-icon bg-amber-400">
              <i class="fas fa-shield-halved text-white text-base"></i>
            </div>
            <div class="min-w-0">
              <span class="item-title-sm">{{ getRouteUri(route) }}</span>
              <span class="item-subtitle">{{ getRouteHost(route) }}</span>
            </div>
          </div>

          <div class="card-prop-row">
            <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('描述') }}</span>
            <span class="text-xs text-slate-500">{{ route.name || route.id }}</span>
          </div>

          <div class="card-prop-row-start">
            <span class="prop-label-start">{{ $t('用户') }}</span>
            <div class="flex flex-wrap gap-1.5">
              <span v-for="consumer in (route.consumers || [])" :key="consumer" class="badge bg-amber-50 text-amber-800 gap-1.5">
                <i class="fas fa-user text-amber-500 text-[10px]"></i>
                <span class="break-all">{{ consumer }}</span>
              </span>
            </div>
          </div>

          <div class="card-actions">
            <button v-if="portal.hasPerm('POST /api/apisix/whitelist')" class="btn-icon btn-icon-blue" :title="$t('编辑授权')" @click="openEditModal(route)">
              <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑授权') }}</span>
            </button>
            <button v-if="portal.hasPerm('POST /api/apisix/whitelist/user')" class="btn-icon btn-icon-amber" :title="$t('新建用户')" @click="openAddUserModal(route)">
              <i class="fas fa-user-plus text-xs"></i><span class="text-xs ml-1">{{ $t('新建用户') }}</span>
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>

  <WhitelistEditModal ref="editModalRef" @success="loadWhitelist" />

  <BaseModal v-model="addUser.open" :title="$t('新建授权用户')" :loading="addUser.loading" confirm-class="btn-amber" @confirm="handleAddUser">
    <div class="space-y-4 p-1">
      <div v-if="addUser.route">
        <label class="form-label">{{ $t('路由') }}</label>
        <div class="detail-value text-sm text-slate-700">
          {{ addUser.route.name || addUser.route.id }} - {{ getRouteUri(addUser.route) }}
        </div>
        <p class="form-help">{{ $t('新建 Consumer 并加入当前路由访问授权') }}</p>
      </div>

      <div class="space-y-3">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('用户名') }} <span class="text-red-500">*</span></span>
            <input v-model="addUser.newUsername" type="text" class="input" :placeholder="$t('请输入 Consumer 用户名')" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">key-auth key <span class="text-red-500">*</span></span>
            <input v-model="addUser.newKey" type="text" class="input" :placeholder="$t('请输入 API Key')" />
          </label>
          <p class="form-help">{{ $t('提交后会先创建 Consumer 并配置 key-auth，再加入路由访问授权') }}</p>
        </div>
      </div>
    </div>

    <template #confirm-text>
      {{ $t('创建并加入') }}
    </template>
  </BaseModal>
</template>
