<script lang="ts">
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CaddyInfo, CaddyMonitorValues } from '@/service/types'

import HttpMonitor from './http-monitor.vue'

@Component({ components: { HttpMonitor } })
class CaddyOverview extends Vue {
    portal = usePortal()
    @Prop({ type: Number, required: true }) readonly range!: number
    @Ref readonly monitorRef!: InstanceType<typeof HttpMonitor>

    readonly inspectMonitor = api.monitorCaddyInspect
    readonly connectionValue = (reading: CaddyMonitorValues) => reading.inFlightRequests

    // ─── 数据属性 ───
    info: CaddyInfo | null = null
    monitorVersion = ''
    private infoRequest: Promise<void> | null = null

    get version() {
        return this.portal.hasPerm('GET /api/monitor/caddy') ? this.monitorVersion : ''
    }

    get loading() {
        return this.infoRequest !== null
    }

    readonly statCards: { key: Exclude<keyof CaddyInfo, 'available'>; label: string; icon: string }[] = [
        { key: 'routes', label: '路由总数', icon: 'fa-route' },
        { key: 'servers', label: 'Server 数', icon: 'fa-server' },
        { key: 'certs', label: 'SSL 证书', icon: 'fa-lock' },
        { key: 'hasTls', label: 'TLS 启用', icon: 'fa-certificate' },
    ]

    // ─── 方法 ───
    load(refreshMonitor = true) {
        if (refreshMonitor) {
            void this.monitorRef?.load()
        }
        return this.infoRequest ??= this.loadInfo().finally(() => { this.infoRequest = null })
    }

    private async loadInfo() {
        try {
            if (!this.portal.hasPerm('GET /api/caddy/info')) {
                this.info = null
                return
            }

            this.info = (await api.caddyInfoInspect()).payload || null
        } catch {
            this.info = null
        }
    }

    cardValue(key: Exclude<keyof CaddyInfo, 'available'>): string | number {
        const value = this.info?.[key]
        return typeof value === 'boolean' ? (value ? 'Y' : 'N') : value ?? 0
    }

    // ─── 生命周期 ───
    mounted() {
        this.load(false)
    }
}

export default toNative(CaddyOverview)
</script>

<template>
  <div class="space-y-4">
    <HttpMonitor
      v-if="portal.hasPerm('GET /api/monitor/caddy')"
      ref="monitorRef"
      chart-prefix="caddy"
      color="#4f46e5"
      request-label="代理请求速率"
      connection-label="在途请求"
      :connection-value="connectionValue"
      :inspect="inspectMonitor"
      :range="range"
      @version="monitorVersion = $event"
    />
    <div v-if="portal.hasPerm('GET /api/caddy/info') || version" :class="{ 'border-t border-slate-200/70 pt-3': portal.hasPerm('GET /api/monitor/caddy') }" :aria-busy="loading">
      <div v-if="loading" class="flex items-center gap-2 py-1" role="status">
        <div class="spinner-md"></div>
        <span class="text-slate-400 text-sm">{{ $t('加载中...') }}</span>
      </div>
      <p v-else-if="portal.hasPerm('GET /api/caddy/info') && !info?.available" class="text-xs text-amber-700" :title="$t('请确认 Caddy admin api 是否正常运行')" role="status">{{ $t('无法获取 Caddy 信息') }}</p>
      <dl v-if="version || (!loading && portal.hasPerm('GET /api/caddy/info') && info?.available)" class="resource-service-summary">
        <template v-if="!loading && portal.hasPerm('GET /api/caddy/info') && info?.available">
          <div v-for="card in statCards" :key="card.key">
            <dt><i :class="['fas', card.icon]" aria-hidden="true"></i>{{ $t(card.label) }}</dt>
            <dd>{{ cardValue(card.key) }}</dd>
          </div>
        </template>
        <div v-if="version">
          <dt class="shrink-0"><i class="fas fa-code-branch" aria-hidden="true"></i>{{ $t('软件版本') }}</dt>
          <dd class="min-w-0 shrink wrap-anywhere text-right">{{ version }}</dd>
        </div>
      </dl>
    </div>
  </div>
</template>
