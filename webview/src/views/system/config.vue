<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { useConfigStore, usePortal } from '@/stores'

@Component
class ConfigLayout extends Vue {
    portal = usePortal()
    config = useConfigStore()

    get canView() {
        return this.portal.hasPerm('GET /api/system/config')
    }

    get canUpdate() {
        return this.canView && this.portal.hasPerm('PUT /api/system/config')
    }

    // 有权限、已加载、无进行中的请求且存在未保存改动时才可保存
    get canSave() {
        const { loaded, loading, saving } = this.config
        return this.canUpdate && loaded && !loading && !saving && this.config.hasUnsaved()
    }

    get isMetricsConfig() {
        return this.$route.name === 'config-metrics'
    }

    get metricsOnly() {
        return this.isMetricsConfig && this.portal.hasPerm('metrics') && !this.canView
    }

    get pageTitle() {
        if (this.isMetricsConfig) {
            return '监控指标'
        }
        return this.$route.name === 'config-alert' ? '告警通知' : '系统配置'
    }

    get pageDescription() {
        if (this.isMetricsConfig) {
            return '监控采集与指标出口'
        }
        return this.$route.name === 'config-alert' ? '通知通道、资源阈值与应用故障告警' : ''
    }

    // 刷新/关闭页面时提醒未保存改动（浏览器原生弹窗）
    onBeforeUnload = (event: BeforeUnloadEvent) => {
        if (!this.canUpdate || !this.config.hasUnsaved()) {
            return
        }
        event.preventDefault()
        event.returnValue = ''
    }

    @Watch('canView', { immediate: true })
    async onCanViewChange(canView: boolean) {
        // 切换节点后，启动接口可能在布局挂载后才返回权限。
        if (canView && !this.config.loaded) {
            await this.config.load()
        }
    }

    // ─── 方法 ───

    async reloadConfig() {
        if (!this.canView || this.config.loading || this.config.saving) {
            return
        }
        if (this.config.hasUnsaved()) {
            this.portal.showConfirm({
                title: this.$t('放弃修改并重新加载'),
                message: this.$t('当前修改尚未保存，重新加载将丢弃这些修改。'),
                icon: 'fa-rotate',
                iconColor: 'amber',
                confirmText: this.$t('重新加载'),
                danger: true,
                onConfirm: () => this.config.load()
            })
            return
        }
        await this.config.load()
    }

    async saveConfig() {
        if (!this.canSave) {
            return
        }
        const session = this.portal.sessionVersion
        let refreshed = false
        const result = await this.config.saveAll(async () => {
            refreshed = await this.portal.refreshAfterConfigSave()
        })
        if (!result || session !== this.portal.sessionVersion) {
            return
        }
        if (result === 'applied' && refreshed) {
            this.portal.showNotification('success', this.$t('配置已保存并加载，部分设置仍需重启生效'))
        } else if (result === 'applied') {
            this.portal.showNotification('warning', this.$t('配置已生效，但页面未能更新，请刷新页面'))
        } else if (result === 'mismatch') {
            this.portal.showNotification('warning', this.$t('当前保存的配置版本与本次提交不一致'))
        } else {
            this.portal.showNotification('warning', this.$t('配置已保存，但尚未确认生效'))
        }
    }

    // ─── 生命周期 ───
    mounted() {
        window.addEventListener('beforeunload', this.onBeforeUnload)
    }

    unmounted() {
        window.removeEventListener('beforeunload', this.onBeforeUnload)
    }
}

export default toNative(ConfigLayout)
</script>

<template>
  <div class="page">
    <!-- Toolbar -->
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-indigo-500">
            <i class="fas fa-gear text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t(pageTitle) }}</h1>
            <p class="title-subtitle">{{ $t(pageDescription || '按分组管理服务器、认证、网关与容器参数') }}</p>
          </div>
        </div>
        <div class="action-group">
          <button v-if="canView" type="button" class="btn btn-secondary" :disabled="config.loading || config.saving" :aria-busy="config.loading" @click="reloadConfig">
            <i :class="config.loading ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'"></i>{{ $t('重新加载') }}
          </button>
          <button v-if="canUpdate" type="submit" form="config-form" class="btn btn-indigo whitespace-nowrap" :disabled="!canSave" :aria-busy="config.saving">
            <i v-if="config.saving" class="fas fa-spinner fa-spin"></i>
            <i v-else class="fas fa-floppy-disk"></i>
            <span>{{ $t('保存') }}</span>
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-indigo-500">
            <i class="fas fa-gear text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t(pageTitle) }}</h1>
            <p class="title-subtitle-truncate">{{ $t(pageDescription || '服务器、认证、网关与容器参数') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button v-if="canView" type="button" class="btn btn-secondary btn-square" :title="$t('重新加载')" :disabled="config.loading || config.saving" :aria-busy="config.loading" @click="reloadConfig">
            <i :class="config.loading ? 'fas fa-spinner fa-spin text-sm' : 'fas fa-rotate text-sm'"></i>
          </button>
          <button v-if="canUpdate" type="submit" form="config-form" class="btn btn-indigo btn-square" :title="$t('保存')" :disabled="!canSave" :aria-busy="config.saving">
            <i v-if="config.saving" class="fas fa-spinner fa-spin text-sm"></i>
            <i v-else class="fas fa-floppy-disk text-sm"></i>
          </button>
        </div>
      </div>
    </div>

    <form v-if="isMetricsConfig && (canView || metricsOnly)" id="config-form" class="card-body" @submit.prevent="saveConfig">
      <router-view />
    </form>

    <template v-if="!metricsOnly">
      <div v-if="!canView" class="card-body">
        <div class="empty-state">
          <div class="empty-state-icon">
            <i class="fas fa-lock text-4xl text-slate-300"></i>
          </div>
          <p class="empty-state-title">{{ $t('无权限查看系统配置') }}</p>
          <p class="empty-state-description">{{ $t('请联系管理员调整账号权限') }}</p>
        </div>
      </div>

      <div v-else-if="!config.loaded && !config.error" class="card-body">
        <div class="empty-state">
          <div class="spinner-lg"></div>
          <p class="text-slate-500">{{ $t('加载中...') }}</p>
        </div>
      </div>

      <div v-else-if="config.error && !config.loaded" class="card-body">
        <div class="empty-state">
          <div class="empty-state-icon">
            <i class="fas fa-triangle-exclamation text-4xl text-red-400"></i>
          </div>
          <p class="empty-state-title">{{ $t('加载系统配置失败') }}</p>
          <p class="text-sm text-slate-400 mb-4">{{ $t('请检查网络或权限后重试') }}</p>
          <button type="button" class="btn btn-secondary" @click="config.load()">
            <i class="fas fa-rotate"></i>{{ $t('重新加载') }}
          </button>
        </div>
      </div>

      <template v-else>
        <div v-if="!canUpdate" class="card-body pb-0">
          <div class="flex items-center gap-2 px-3 py-2.5 rounded-xl bg-amber-50 border border-amber-200 text-amber-700 text-sm">
            <i class="fas fa-eye"></i>
            <span>{{ $t('当前账号仅有查看权限，配置项不可修改') }}</span>
          </div>
        </div>
        <form v-if="!isMetricsConfig" id="config-form" class="card-body" @submit.prevent="saveConfig">
          <fieldset :disabled="!canUpdate || config.saving || config.loading" class="space-y-6 min-w-0">
            <router-view />
          </fieldset>
        </form>
      </template>
    </template>
  </div>
</template>
