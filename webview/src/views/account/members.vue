<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { MemberInfo } from '@/service/types'

import PageSearch from '@/component/page-search.vue'

import MemberEditModal from './widget/member-edit-modal.vue'

@Component({
    components: { PageSearch, MemberEditModal }
})
class Members extends Vue {
    portal = usePortal()

    // ─── Refs ───
    @Ref readonly memberEditModalRef!: InstanceType<typeof MemberEditModal>

    // ─── 数据属性 ───
    members: MemberInfo[] = []
    loading = false
    loadFailed = false
    searchText = ''

    get filteredMembers() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.members
        }
        return this.members.filter((m: MemberInfo) =>
            (m.username || '').toLowerCase().includes(keyword) ||
            (m.description || '').toLowerCase().includes(keyword) ||
            (m.homeDirectory || '').toLowerCase().includes(keyword) ||
            (m.permissions || []).join(' ').toLowerCase().includes(keyword)
        )
    }

    // ─── 方法 ───
    async loadMembers() {
        if (this.loading) {
            return
        }
        this.loading = true
        this.loadFailed = false
        try {
            const res = await api.accountMemberList()
            this.members = res.payload || []
        } catch (error) {
            this.loadFailed = true
            throw error
        } finally {
            this.loading = false
        }
    }

    openCreateMember() {
        this.memberEditModalRef?.show(null)
    }

    openEditMember(m: MemberInfo) {
        this.memberEditModalRef?.show(m)
    }

    handleDeleteMember(m: MemberInfo) {
        this.portal.showConfirm({
            title: this.$t('删除成员'),
            message: this.$t('确定要删除成员 <strong class="text-slate-900">{0}</strong> 吗？此操作仅从配置文件移除，不删除家目录。', m.username),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.accountMemberDelete(m.username)
                this.portal.showNotification('success', this.$t('成员删除成功'))
                this.loadMembers()
            }
        })
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadMembers()
    }
}

export default toNative(Members)
</script>

<template>
  <div class="page">
    <!-- Toolbar Bar -->
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-blue-500">
            <i class="fas fa-users text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('用户管理') }}</h1>
            <p class="text-xs text-slate-500">{{ $t('管理可登录系统的成员与权限') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="account-members" :placeholder="$t('请输入搜索关键词...')" focus-color="blue" type-to-search />
          <button type="button" class="btn btn-secondary" @click="loadMembers">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
          <button v-if="portal.hasPerm('POST /api/account/member')" type="button" class="btn btn-blue" @click="openCreateMember">
            <i class="fas fa-plus"></i>{{ $t('新建用户') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-blue-500">
            <i class="fas fa-users text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('用户管理') }}</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('管理可登录系统的成员与权限') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button type="button" class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadMembers">
            <i class="fas fa-rotate text-sm"></i>
          </button>
          <button v-if="portal.hasPerm('POST /api/account/member')" type="button" class="btn btn-blue btn-square" :title="$t('新建用户')" @click="openCreateMember">
            <i class="fas fa-plus text-sm"></i>
          </button>
        </div>
      </div>
    </div>
    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="account-members" :placeholder="$t('请输入搜索关键词...')" width-class="w-full" focus-color="blue" />
    </div>

    <!-- Loading -->
    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <!-- Empty -->
    <div v-else-if="loadFailed && members.length === 0" class="card-body">
      <div class="empty-state" role="status">
        <div class="empty-state-icon"><i class="fas fa-triangle-exclamation text-4xl text-amber-500" aria-hidden="true"></i></div>
        <p class="text-slate-600 font-medium mb-2">{{ $t('加载失败') }}</p>
        <button type="button" class="btn btn-secondary" @click="loadMembers">{{ $t('重试') }}</button>
      </div>
    </div>

    <div v-else-if="filteredMembers.length === 0" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-users text-4xl text-slate-300"></i>
        </div>
        <p class="text-slate-600 font-medium mb-1">{{ members.length === 0 ? $t('暂无成员') : $t('未找到匹配成员') }}</p>
        <p class="text-sm text-slate-400">{{ members.length === 0 ? $t('点击「新建用户」创建成员') : $t('尝试更换关键词或清空搜索条件') }}</p>
      </div>
    </div>

    <!-- Table -->
    <template v-else>
      <!-- 桌面端表格 -->
      <div class="card-table hidden md:block">
        <table class="w-full border-collapse">
          <thead>
            <tr class="bg-slate-100 border-b border-slate-200">
              <th class="th">{{ $t('用户名') }}</th>
              <th class="th">{{ $t('家目录') }}</th>
              <th class="th">{{ $t('权限') }}</th>
              <th class="w-28 th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="m in filteredMembers" :key="m.username" class="hover:bg-slate-50 transition-colors">
              <td class="px-4 py-3 max-w-[280px]">
                <div class="inline-info">
                  <div class="row-icon bg-blue-500">
                    <i class="fas fa-user text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ m.username }}</span>
                    <span v-if="m.description" class="item-subtitle">{{ m.description }}</span>
                  </div>
                </div>
              </td>
              <td class="px-4 py-3">
                <code class="text-xs text-slate-600 font-mono">{{ m.homeDirectory }}</code>
              </td>
              <td class="td-text">
                <template v-if="m.founder"><i class="fas fa-crown text-violet-400 mr-1"></i>{{ $t('创始人') }}</template>
                <template v-else-if="m.permissions && m.permissions.length > 0"><i class="fas fa-key text-amber-400 mr-1"></i>{{ m.permissions.length }} {{ $t('条') }}</template>
                <span v-else class="text-slate-400">-</span>
              </td>
              <td class="px-4 py-3">
                <div class="table-actions">
                  <button v-if="!m.founder && portal.hasPerm('PUT /api/account/member/:username')" class="btn-icon btn-icon-blue" :title="$t('编辑')" @click="openEditMember(m)">
                    <i class="fas fa-pen text-xs"></i>
                  </button>
                  <button v-if="!m.founder && portal.hasPerm('DELETE /api/account/member/:username')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="handleDeleteMember(m)">
                    <i class="fas fa-trash text-xs"></i>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 移动端卡片 -->
      <div class="card-body md:hidden space-y-3">
        <div v-for="m in filteredMembers" :key="m.username" class="card-interactive">
          <!-- 顶部：用户信息 -->
          <div class="flex items-center justify-between mb-3">
            <div class="title-group flex-1">
              <div class="list-icon bg-blue-500">
                <i class="fas fa-user text-white text-base"></i>
              </div>
              <div class="min-w-0">
                <span class="item-title-sm">{{ m.username }}</span>
                <span v-if="m.description" class="item-subtitle">{{ m.description }}</span>
              </div>
            </div>
          </div>
          <!-- 创始人标识 -->
          <div v-if="m.founder" class="card-prop-row">
            <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('身份') }}</span>
            <span class="text-xs text-slate-500"><i class="fas fa-crown text-violet-400 mr-1"></i>{{ $t('创始人') }}</span>
          </div>
          <!-- 家目录 -->
          <div class="card-prop-row-start">
            <span class="prop-label-start">{{ $t('家目录') }}</span>
            <code class="text-xs bg-slate-100 px-2 py-0.5 rounded break-all">{{ m.homeDirectory }}</code>
          </div>
          <!-- 路由权限 -->
          <div class="card-prop-row">
            <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('权限') }}</span>
            <span v-if="m.permissions && m.permissions.length > 0" class="text-xs text-slate-500"><i class="fas fa-key text-amber-400 mr-1"></i>{{ m.permissions.length }} {{ $t('条') }}</span>
            <span v-else class="text-xs text-slate-400">-</span>
          </div>
          <!-- 底部：操作按鈕 -->
          <div class="card-actions">
            <button v-if="!m.founder && portal.hasPerm('PUT /api/account/member/:username')" class="btn-icon btn-icon-blue" :title="$t('编辑')" @click="openEditMember(m)">
              <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span>
            </button>
            <button v-if="!m.founder && portal.hasPerm('DELETE /api/account/member/:username')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="handleDeleteMember(m)">
              <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>

  <MemberEditModal ref="memberEditModalRef" @success="loadMembers" />
</template>
