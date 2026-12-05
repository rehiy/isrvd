<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CaddyGlobal } from '@/service/types'

import { caddyConfigReloadConfirm } from '@/helper/caddy'

import ToggleCard from '@/component/toggle-card.vue'

@Component({ components: { ToggleCard } })
class CaddyGlobalConfig extends Vue {
    portal = usePortal()

    loading = false
    saving  = false
    loaded = false
    loadedDraft = ''

    // ─── 表单字段 ───
    logLevel      = ''
    logFormat     = ''
    email         = ''
    acmeCA        = ''
    localCerts    = false
    onDemandTLS   = false
    onDemandAsk   = ''
    gracePeriod   = ''

    // ─── 生命周期 ───
    mounted() {
        this.load()
    }

    get draft(): CaddyGlobal {
        return {
            logLevel:      this.logLevel      || undefined,
            logFormat:     this.logFormat     || undefined,
            email:         this.email         || undefined,
            acmeCA:        this.acmeCA        || undefined,
            localCerts:    this.localCerts    || undefined,
            onDemandTLS:   this.onDemandTLS   || undefined,
            onDemandAsk:   this.onDemandAsk   || undefined,
            gracePeriod:   this.gracePeriod   || undefined,
        }
    }

    get canSave() {
        return this.loaded && !this.loading && !this.saving &&
            this.portal.hasPerm('GET /api/caddy/global') &&
            this.portal.hasPerm('PUT /api/caddy/global')
    }

    async load() {
        if (this.loading || this.saving) {
            return
        }
        if (this.loadedDraft && JSON.stringify(this.draft) !== this.loadedDraft) {
            this.portal.showConfirm(caddyConfigReloadConfirm(this.$t, () => this.fetchConfig()))
            return
        }
        await this.fetchConfig()
    }

    async fetchConfig() {
        if (this.loading || !this.portal.hasPerm('GET /api/caddy/global')) {
            return
        }
        this.loading = true
        this.loaded = false
        try {
            const data = (await api.caddyGlobalInspect()).payload
            if (!data) {
                this.portal.showNotification('error', this.$t('加载失败，请刷新重试'))
                return
            }
            this.logLevel      = data.logLevel      ?? ''
            this.logFormat     = data.logFormat     ?? ''
            this.email         = data.email         ?? ''
            this.acmeCA        = data.acmeCA        ?? ''
            this.localCerts    = data.localCerts    ?? false
            this.onDemandTLS   = data.onDemandTLS   ?? false
            this.onDemandAsk   = data.onDemandAsk   ?? ''
            this.gracePeriod   = data.gracePeriod   ?? ''
            this.loadedDraft = JSON.stringify(this.draft)
            this.loaded = true
        } finally {
            this.loading = false
        }
    }

    async save() {
        if (!this.canSave) {
            return
        }
        const payload = this.draft
        this.saving = true
        try {
            await api.caddyGlobalUpdate(payload)
            this.loadedDraft = JSON.stringify(payload)
            this.portal.showNotification('success', this.$t('全局选项已保存'))
            await this.fetchConfig()
        } finally {
            this.saving = false
        }
    }
}

export default toNative(CaddyGlobalConfig)
</script>

<template>
  <div class="page">
    <!-- 页头 -->
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="title-group-static">
          <div class="page-icon bg-violet-500">
            <i class="fas fa-sliders text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('全局选项') }}</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('配置 TLS 自动化、日志级别与服务参数') }}</p>
          </div>
        </div>
        <div class="action-group">
          <button class="btn btn-secondary" :disabled="loading || saving || !portal.hasPerm('GET /api/caddy/global')" @click="load()">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
          <button v-if="portal.hasPerm('PUT /api/caddy/global')" :disabled="!canSave" :aria-busy="saving" class="btn btn-violet" @click="save()">
            <i v-if="saving" class="fas fa-spinner fa-spin"></i>
            <i v-else class="fas fa-floppy-disk"></i>
            {{ $t('保存') }}
          </button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group">
          <div class="page-icon bg-violet-500">
            <i class="fas fa-sliders text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('全局选项') }}</h1>
            <p class="text-xs text-slate-500 truncate">{{ $t('TLS、日志与服务参数') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :disabled="loading || saving || !portal.hasPerm('GET /api/caddy/global')" :title="$t('刷新')" @click="load()">
            <i class="fas fa-rotate text-sm"></i>
          </button>
          <button v-if="portal.hasPerm('PUT /api/caddy/global')" :disabled="!canSave" :aria-busy="saving" class="btn btn-violet btn-square" :title="$t('保存')" @click="save()">
            <i :class="saving ? 'fas fa-spinner fa-spin text-sm' : 'fas fa-floppy-disk text-sm'"></i>
          </button>
        </div>
      </div>
    </div>

    <!-- 内容区 -->
    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <div v-else-if="!loaded" class="card-body">
      <div class="empty-state">
        <p class="text-slate-500">{{ portal.hasPerm('GET /api/caddy/global') ? $t('加载失败，请刷新重试') : $t('没有权限') }}</p>
      </div>
    </div>
    <fieldset v-else class="card-body max-w-4xl space-y-4" :disabled="saving || !portal.hasPerm('PUT /api/caddy/global')">
      <div class="divide-y divide-slate-100">
        <!-- 证书签发 -->
        <div class="pb-6">
          <div class="config-section-heading mb-4">
            <h2 class="config-section-title">{{ $t('证书签发') }}</h2>
            <p class="config-section-description">{{ $t('配置 ACME 签发、自签证书与按需 TLS') }}</p>
          </div>
          <div class="grid grid-cols-1 md:grid-cols-2 gap-4 mb-4" :class="{ 'opacity-50 pointer-events-none': localCerts }">
            <div>
              <label class="block">
                <span class="form-label">{{ $t('ACME 邮箱') }}</span>
                <input v-model="email" type="email" class="input" :placeholder="$t('请输入 ACME 邮箱')" />
              </label>
              <p class="text-xs text-slate-400 mt-1">{{ $t("Let's Encrypt 证书申请邮箱，启用 HTTPS 自动签发时必填，例如：your@email.com") }}</p>
            </div>
            <div>
              <label class="block">
                <span class="form-label">{{ $t('ACME 目录 URL') }}</span>
                <input v-model="acmeCA" type="text" class="input" :placeholder="$t('请输入 ACME 目录 URL（可选）')" />
              </label>
              <p class="text-xs text-slate-400 mt-1">{{ $t("自定义 CA 目录，如 ZeroSSL 或私有 ACME CA，留空则使用 Let's Encrypt") }}</p>
            </div>
          </div>
          <div class="space-y-4">
            <ToggleCard v-model="localCerts" :violet="true" :label="$t('使用本地自签证书（internal issuer）')" :desc="$t('不走 ACME，由 Caddy 自动签发本地信任证书；启用后 ACME 邮箱和目录设置将被忽略')" />
            <ToggleCard v-model="onDemandTLS" :violet="true" :label="$t('启用 On-Demand TLS')">
              <template #desc>{{ $t('连接时动态申请证书，适合域名数量不固定的多租户场景；生产环境需配合') }} <code class="px-1 bg-slate-100 rounded">ask</code> {{ $t('端点防滥用') }}</template>
              <div>
                <label class="block">
                  <span class="form-label">{{ $t('Ask 鉴权端点') }}</span>
                  <input v-model="onDemandAsk" type="text" class="input" :placeholder="$t('请输入 Ask 鉴权端点（可选）')" />
                </label>
                <p class="text-xs text-slate-400 mt-1">{{ $t('Caddy 在申请证书前会向此 URL 发起 GET 请求，返回 2xx 则允许，例如：http://localhost:9090/tls-ask；留空时不配置鉴权（仅测试环境使用）') }}</p>
              </div>
            </ToggleCard>
          </div>
        </div>

        <!-- 系统 -->
        <div class="pt-6">
          <div class="config-section-heading mb-4">
            <h2 class="config-section-title">{{ $t('系统') }}</h2>
            <p class="config-section-description">{{ $t('配置日志级别、输出格式与优雅关闭等待时间') }}</p>
          </div>
          <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
            <div>
              <label class="block">
                <span class="form-label">{{ $t('日志级别') }}</span>
                <select v-model="logLevel" class="input">
                  <option value="">{{ $t('默认（INFO）') }}</option>
                  <option value="DEBUG">DEBUG</option>
                  <option value="INFO">INFO</option>
                  <option value="WARN">WARN</option>
                  <option value="ERROR">ERROR</option>
                </select>
              </label>
              <p class="text-xs text-slate-400 mt-1">{{ $t('全局默认日志级别') }}</p>
            </div>
            <div>
              <label class="block">
                <span class="form-label">{{ $t('日志格式') }}</span>
                <select v-model="logFormat" class="input">
                  <option value="">{{ $t('默认（console）') }}</option>
                  <option value="console">console</option>
                  <option value="json">json</option>
                </select>
              </label>
              <p class="text-xs text-slate-400 mt-1">{{ $t('结构化日志输出格式') }}</p>
            </div>
            <div>
              <label class="block">
                <span class="form-label">{{ $t('优雅关闭等待') }}</span>
                <input v-model="gracePeriod" type="text" class="input" :placeholder="$t('请输入优雅关闭等待时间（可选）')" />
              </label>
              <p class="text-xs text-slate-400 mt-1">{{ $t('重载/关闭时等待现有连接结束的最长时间') }}</p>
            </div>
          </div>
        </div>
      </div>
    </fieldset>
  </div>
</template>
