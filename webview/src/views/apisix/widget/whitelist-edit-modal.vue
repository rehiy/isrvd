<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixConsumer, ApisixKeyAuthConfig, ApisixRoute } from '@/service/types'

import Combobox from '@/component/combobox.vue'
import BaseModal from '@/component/modal.vue'
import ToggleCard from '@/component/toggle-card.vue'

// 表单初始值
const defaultFormData = () => ({
    routeId: '',
    keyAuthHeader: 'token',
    keyAuthQuery: 'token',
    hideCredentials: false,
})

@Component({
    expose: ['show'],
    components: { BaseModal, Combobox, ToggleCard },
    emits: ['success']
})
class WhitelistEditModal extends Vue {
    portal = usePortal()

    isOpen = false
    modalLoading = false
    editingRoute: ApisixRoute | null = null
    routes: ApisixRoute[] = []
    consumers: ApisixConsumer[] = []
    whitelistConsumers: string[] = []
    formData = defaultFormData()

    private removeConfirm: (() => Promise<void>) | null = null

    // 是否为编辑模式
    get isEdit() {
        return !!this.editingRoute
    }

    // 弹窗标题
    get modalTitle() {
        return this.isEdit ? this.$t('编辑路由访问授权') : this.$t('配置路由访问授权')
    }

    // 确认按钮文案
    get confirmText() {
        if (this.isEdit && this.whitelistConsumers.length === 0) {
            return this.$t('删除授权')
        }
        return this.isEdit ? this.$t('保存') : this.$t('添加')
    }

    // 可配置授权的路由，编辑时仅当前路由
    get selectableRoutes() {
        if (this.isEdit && this.editingRoute) {
            return [this.editingRoute]
        }
        return this.routes.filter(route => {
            if (!route.id) {
                return false
            }
            const plugins = route.plugins || {}
            return !plugins['consumer-restriction']
        })
    }

    // 当前选中的路由
    get selectedRoute() {
        return this.selectableRoutes.find(route => route.id === this.formData.routeId)
    }

    // 提交用的 key-auth 配置
    get keyAuthConfig(): ApisixKeyAuthConfig {
        const config: ApisixKeyAuthConfig = {
            header: this.formData.keyAuthHeader.trim(),
            hide_credentials: this.formData.hideCredentials,
        }
        const query = this.formData.keyAuthQuery.trim()
        if (query) {
            config.query = query
        }
        return config
    }

    // 路由选项的显示文本
    getRouteLabel(route: ApisixRoute) {
        return `${route.name || route.id} - ${(route.uris?.length ? route.uris.join(', ') : route.uri) || '-'}`
    }

    // 恢复表单初始值
    resetForm() {
        this.editingRoute = null
        Object.assign(this.formData, defaultFormData())
        this.whitelistConsumers = []
    }

    // 打开白名单弹窗；未指定路由时可选择任意路由。
    async show(route?: ApisixRoute) {
        const canListConsumers = this.portal.hasPerm('GET /api/apisix/consumers')
        if (this.modalLoading || this.isOpen || (!route && !this.portal.hasPerm('GET /api/apisix/routes'))) {
            return
        }
        this.resetForm()
        this.routes = []
        this.consumers = []
        this.editingRoute = route || null
        if (route) {
            const keyAuth = (route.plugins?.['key-auth'] as Record<string, unknown>) || {}
            Object.assign(this.formData, {
                routeId: route.id || '',
                keyAuthHeader: (keyAuth.header as string) || 'token',
                keyAuthQuery: (keyAuth.query as string) || '',
                hideCredentials: !!keyAuth.hide_credentials,
            })
            this.whitelistConsumers = [...(route.consumers || [])]
        }

        this.isOpen = true
        this.modalLoading = true
        try {
            const [routes, consumers] = await Promise.allSettled([
                route ? undefined : api.apisixRouteList(),
                canListConsumers ? api.apisixConsumerList() : undefined,
            ])
            this.routes = routes.status === 'fulfilled' ? routes.value?.payload ?? [] : []
            this.consumers = consumers.status === 'fulfilled' ? consumers.value?.payload ?? [] : []
        } finally {
            this.modalLoading = false
        }
    }

    // 搜索尚未授权的消费者
    filteredConsumers(query: string) {
        const q = query.toLowerCase()
        return this.consumers
            .filter(consumer => !this.whitelistConsumers.includes(consumer.username))
            .filter(consumer => {
                if (!q) {
                    return true
                }
                return consumer.username.toLowerCase().includes(q) || (consumer.desc || '').toLowerCase().includes(q)
            })
            .slice(0, 8)
    }

    // 消费者标签的配色
    consumerTagClass() {
        return 'bg-amber-50 text-amber-800 border border-amber-200'
    }

    // 更新授权的消费者
    updateWhitelistConsumers(value: string | string[]) {
        if (!this.modalLoading) {
            this.whitelistConsumers = Array.isArray(value) ? value : []
        }
    }

    // 保存白名单；清空授权用户时需再次确认。
    async handleConfirm() {
        if (!this.isOpen || this.modalLoading) {
            return
        }
        if (!this.formData.routeId) {
            return this.portal.showNotification('error', this.$t('请选择要配置访问授权的路由'))
        }
        if (!this.isEdit && this.whitelistConsumers.length === 0) {
            return this.portal.showNotification('error', this.$t('授权用户不能为空'))
        }

        if (this.whitelistConsumers.length === 0) {
            const onConfirm = async () => {
                if (this.isOpen) {
                    await this.saveWhitelist([])
                }
            }
            this.removeConfirm = onConfirm
            this.portal.showConfirm({
                title: this.$t('删除授权'),
                message: this.$t('删除白名单后，其他认证规则仍然生效；若未配置其他认证，路由可能变为公开。确定继续吗？'),
                icon: 'fa-triangle-exclamation',
                iconColor: 'red',
                confirmText: this.$t('删除授权'),
                danger: true,
                onConfirm,
            })
            return
        }
        await this.saveWhitelist([...this.whitelistConsumers])
    }

    // 提交白名单，空列表表示删除该路由的授权。
    private async saveWhitelist(consumers: string[]) {
        const deleting = consumers.length === 0
        this.modalLoading = true
        try {
            await api.apisixWhitelistCreate({
                route_id: this.formData.routeId,
                consumers,
                key_auth: deleting ? undefined : this.keyAuthConfig,
            })
            this.portal.showNotification('success', deleting ? this.$t('访问授权删除成功') : this.$t('访问授权更新成功'))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }

    beforeUnmount() {
        this.isOpen = false
        if (this.removeConfirm && this.portal.confirm.onConfirm === this.removeConfirm) {
            this.portal.closeConfirm()
        }
    }
}

export default toNative(WhitelistEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="modalTitle" :loading="modalLoading" confirm-class="btn-amber" @confirm="handleConfirm">
    <fieldset class="space-y-4" :disabled="modalLoading">
      <div v-if="isEdit">
        <label class="form-label">{{ $t('路由') }}</label>
        <div class="detail-value text-sm text-slate-700">
          {{ editingRoute ? getRouteLabel(editingRoute) : '' }}
        </div>
      </div>
      <div v-else>
        <label class="block">
          <span class="form-label">{{ $t('路由') }} <span class="text-red-500">*</span></span>
          <select v-model="formData.routeId" class="input" :disabled="selectableRoutes.length === 0">
            <option value="">{{ selectableRoutes.length === 0 ? $t('暂无可配置访问授权的路由') : $t('请选择未配置访问授权的路由') }}</option>
            <option v-for="route in selectableRoutes" :key="route.id" :value="route.id">
              {{ getRouteLabel(route) }}
            </option>
          </select>
        </label>
        <p v-if="!selectedRoute" class="form-help">{{ $t('仅展示尚未配置访问授权的路由') }}</p>
      </div>

      <div class="space-y-4">
        <h2 class="section-title">{{ $t('key-auth 插件配置') }}</h2>
        <div class="form-grid form-grid-md gap-3">
          <div>
            <label class="block">
              <span class="form-label">{{ $t('请求头名称') }} <span class="text-red-500">*</span></span>
              <input v-model="formData.keyAuthHeader" type="text" class="input" />
            </label>
            <p class="form-help">{{ $t('客户端通过该 Header 传递 Consumer API Key') }} · {{ $t('例如：token') }}</p>
          </div>
          <div>
            <label class="block">
              <span class="form-label">{{ $t('查询参数名称') }}</span>
              <input v-model="formData.keyAuthQuery" type="text" class="input" />
            </label>
            <p class="form-help">{{ $t('留空表示不启用 Query 参数取 key') }} · {{ $t('例如：token') }}</p>
          </div>
        </div>
        <ToggleCard v-model="formData.hideCredentials" :label="$t('隐藏认证凭据')" :desc="$t('开启后转发到上游前移除请求中的认证凭据')" />
        <p class="form-help">{{ $t('若路由的认证已由其他认证插件管理，key-auth 配置会被忽略') }}</p>
      </div>

      <div>
        <div>
          <label class="form-label">{{ $t('授权用户') }} <span class="text-red-500">*</span></label>
          <Combobox
            :model-value="whitelistConsumers"
            :disabled="modalLoading"
            multiple
            :placeholder="$t('搜索并选择 Consumer，可多选')"
            :search-placeholder="$t('搜索 Consumer')"
            max-height="320px"
            :tag-class="consumerTagClass"
            @update:model-value="updateWhitelistConsumers"
          >
            <template #hint-extra="{ query }">
              <span class="text-xs text-slate-400">{{ filteredConsumers(query).length }} {{ $t('个可选') }}</span>
            </template>

            <template #default="{ query, select, optionAttrs }">
              <div class="select-list p-2">
                <button
                  v-for="consumer in filteredConsumers(query)"
                  v-bind="optionAttrs(consumer.username)"
                  :key="consumer.username"
                  type="button"
                  class="flex w-full items-center gap-2.5 rounded-lg border border-transparent px-2.5 py-2 text-left transition-all duration-150 hover:bg-slate-50"
                  @click="select(consumer.username)"
                >
                  <span class="row-icon bg-violet-50 text-violet-600">
                    <i class="fas fa-user text-xs"></i>
                  </span>
                  <span class="min-w-0 flex-1">
                    <span class="block truncate text-sm font-medium text-slate-700">{{ consumer.username }}</span>
                    <span v-if="consumer.desc" class="item-subtitle">{{ consumer.desc }}</span>
                  </span>
                  <span v-if="consumer.plugins?.['key-auth']" class="rounded-lg bg-emerald-50 px-1.5 py-0.5 text-xs text-emerald-700">key-auth</span>
                </button>
              </div>
            </template>

            <template #empty>
              <div v-if="filteredConsumers('').length === 0" class="select-empty">
                <i class="fas fa-search select-empty-icon"></i>
                <p class="text-sm text-slate-400">{{ consumers.length === 0 ? $t('暂无消费者') : $t('全部已选') }}</p>
              </div>
            </template>
          </Combobox>
          <p class="form-help">{{ $t('路由使用 key-auth 认证时，仅已配置 key-auth 的 Consumer 可通过认证；如需添加新用户，请先在 Consumer 管理中创建') }}</p>
        </div>
      </div>
    </fieldset>

    <template #confirm-text>
      {{ confirmText }}
    </template>
  </BaseModal>
</template>
