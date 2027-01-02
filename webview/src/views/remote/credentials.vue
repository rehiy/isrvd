<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { RemoteCredentialInfo } from '@/service/types'

import PageSearch from '@/component/page-search.vue'
import PageState from '@/component/page-state.vue'

import CredentialEditModal from './widget/credential-edit-modal.vue'

@Component({
    components: { CredentialEditModal, PageSearch, PageState }
})
class RemoteCredentials extends Vue {
    portal = usePortal()
    @Ref readonly editModalRef!: InstanceType<typeof CredentialEditModal>

    // ─── 数据属性 ───
    credentials: RemoteCredentialInfo[] = []
    loading = false
    loadFailed = false
    searchText = ''

    // ─── 计算属性 ───
    // 按搜索词过滤后的凭据
    get filteredCredentials() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.credentials
        }
        return this.credentials.filter((c: RemoteCredentialInfo) =>
            (c.name || '').toLowerCase().includes(keyword) ||
            (c.user || '').toLowerCase().includes(keyword) ||
            (c.description || '').toLowerCase().includes(keyword)
        )
    }

    // ─── 方法 ───
    // 加载凭据列表。
    async loadCredentials() {
        if (this.loading) {
            return
        }
        this.loading = true
        this.loadFailed = false
        try {
            const res = await api.remoteCredentialList()
            this.credentials = res.payload || []
        } catch (error) {
            this.loadFailed = true
            throw error
        } finally {
            this.loading = false
        }
    }

    // 确认后删除凭据。
    handleDelete(cred: RemoteCredentialInfo) {
        this.portal.showConfirm({
            title: this.$t('删除凭据'),
            message: this.$t('确定要删除凭据 <strong class="text-slate-900">{0}</strong> ({1}) 吗？', cred.name, cred.user),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.remoteCredentialDelete(cred.id)
                this.portal.showNotification('success', this.$t('凭据删除成功'))
                this.loadCredentials()
            }
        })
    }

    // ─── 生命周期 ───
    mounted() {
        this.loadCredentials()
    }
}

export default toNative(RemoteCredentials)
</script>

<template>
  <!-- Toolbar -->
  <div class="page">
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="title-group">
          <div class="page-icon bg-purple-500">
            <i class="fas fa-id-card text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('认证凭据') }}</h1>
            <p class="subtitle">{{ $t('管理 SSH 和 RDP 认证凭据，可被多台主机复用') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="remote-credentials" :placeholder="$t('搜索凭据名或用户名...')" focus-color="purple" type-to-search />
          <button class="btn btn-secondary" @click="loadCredentials()">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
          <button v-if="portal.hasPerm('POST /api/remote/credential')" class="btn btn-purple" @click="editModalRef?.show(null)">
            <i class="fas fa-plus"></i>{{ $t('添加凭据') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-purple-500">
            <i class="fas fa-id-card text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('认证凭据') }}</h1>
            <p class="subtitle-truncate">{{ $t('可被多台主机复用') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadCredentials()">
            <i class="fas fa-rotate text-sm"></i>
          </button>
          <button v-if="portal.hasPerm('POST /api/remote/credential')" class="btn btn-purple btn-square" :title="$t('添加凭据')" @click="editModalRef?.show(null)">
            <i class="fas fa-plus text-sm"></i>
          </button>
        </div>
      </div>
    </div>

    <!-- 移动端搜索 -->
    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="remote-credentials" :placeholder="$t('搜索凭据名或用户名...')" width-class="w-full" focus-color="purple" />
    </div>

    <!-- Loading -->
    <PageState v-if="loading" loading />

    <PageState v-else-if="loadFailed && credentials.length === 0" failed :retry="loadCredentials" />

    <PageState v-else-if="filteredCredentials.length === 0" icon="fa-id-card" :title="credentials.length === 0 ? $t('暂无认证凭据') : $t('未找到匹配凭据')" :description="credentials.length === 0 ? $t('点击右上角「添加凭据」创建可复用的认证凭据') : $t('尝试更换关键词或清空搜索条件')" />

    <template v-else>
      <!-- 桌面端表格 -->
      <div class="card-table card-table-desktop">
        <table class="data-table">
          <thead>
            <tr class="data-table-head">
              <th class="th">{{ $t('凭据名称') }}</th>
              <th class="th">{{ $t('用户名') }}</th>
              <th class="th">{{ $t('认证方式') }}</th>
              <th class="th-actions">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="data-table-body">
            <tr v-for="cred in filteredCredentials" :key="cred.id" class="data-table-row">
              <td class="td-resource">
                <div class="inline-info">
                  <div class="row-icon bg-purple-400">
                    <i class="fas fa-id-card text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ cred.name }}</span>
                    <span v-if="cred.description" class="item-subtitle">{{ cred.description }}</span>
                  </div>
                </div>
              </td>
              <td class="td-text"><code class="code-chip bg-slate-100 text-slate-600">{{ (cred.protocol || 'ssh').toUpperCase() }}<template v-if="cred.user"> · {{ cred.user }}</template></code></td>
              <td class="td-text">
                <span v-if="cred.authType === 'privateKey'" class="inline-flex items-center gap-1 text-xs">
                  <i class="fas fa-key text-amber-400"></i>{{ $t('私钥') }}
                </span>
                <span v-else-if="cred.authType === 'password'" class="inline-flex items-center gap-1 text-xs">
                  <i class="fas fa-lock text-slate-400"></i>{{ $t('密码') }}
                </span>
                <span v-else class="text-xs text-slate-400">{{ $t('未设置') }}</span>
              </td>
              <td class="td-actions">
                <div class="table-actions">
                  <button v-if="portal.hasPerm('PUT /api/remote/credential/:id')" class="btn-icon btn-icon-blue" :title="$t('编辑')" :aria-label="$t('编辑')" @click="editModalRef?.show(cred)">
                    <i class="fas fa-pen text-xs"></i>
                  </button>
                  <button v-if="portal.hasPerm('DELETE /api/remote/credential/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" :aria-label="$t('删除')" @click="handleDelete(cred)">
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
        <div v-for="cred in filteredCredentials" :key="cred.id" class="card-interactive">
          <div class="card-info">
            <div class="list-icon bg-purple-400">
              <i class="fas fa-id-card text-white text-base"></i>
            </div>
            <div class="min-w-0">
              <span class="item-title-sm">{{ cred.name }}</span>
              <span v-if="cred.description" class="item-subtitle">{{ cred.description }}</span>
            </div>
          </div>

          <div class="card-prop-start">
            <span class="prop-label-start">{{ $t('用户') }}</span>
            <code class="code-chip bg-slate-100 text-slate-600">{{ (cred.protocol || 'ssh').toUpperCase() }}<template v-if="cred.user"> · {{ cred.user }}</template></code>
          </div>
          <div class="card-prop">
            <span class="prop-label">{{ $t('认证') }}</span>
            <span class="prop-value">
              <span v-if="cred.authType === 'privateKey'"><i class="fas fa-key text-amber-400 mr-1"></i>{{ $t('私钥') }}</span>
              <span v-else-if="cred.authType === 'password'"><i class="fas fa-lock text-slate-400 mr-1"></i>{{ $t('密码') }}</span>
              <span v-else class="text-slate-400">{{ $t('未设置') }}</span>
            </span>
          </div>

          <div class="card-actions">
            <button v-if="portal.hasPerm('PUT /api/remote/credential/:id')" class="btn-icon btn-icon-blue" :title="$t('编辑')" @click="editModalRef?.show(cred)">
              <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span>
            </button>
            <button v-if="portal.hasPerm('DELETE /api/remote/credential/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" @click="handleDelete(cred)">
              <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>

  <CredentialEditModal ref="editModalRef" @success="loadCredentials" />
</template>
