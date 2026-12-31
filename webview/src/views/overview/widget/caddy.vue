<script lang="ts">
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CaddyInfo, CaddyMonitorValues } from '@/service/types'

import HttpMonitor from './http-monitor.vue'

@Component({ components: { HttpMonitor } })
class CaddyOverview extends Vue {
    portal = usePortal()

    // ─── Props ───
    @Prop({ type: Number, required: true }) readonly range!: number

    // ─── Refs ───
    @Ref readonly monitorRef!: InstanceType<typeof HttpMonitor>

    // ─── 数据属性 ───
    readonly inspectMonitor = api.monitorCaddyInspect

    info: CaddyInfo | null = null
    private infoRequest: Promise<void> | null = null

    readonly statCards: { key: Exclude<keyof CaddyInfo, 'available'>; label: string; icon: string }[] = [
        { key: 'routes', label: '路由总数', icon: 'fa-route' },
        { key: 'servers', label: 'Server 数', icon: 'fa-server' },
        { key: 'certs', label: 'SSL 证书', icon: 'fa-lock' },
        { key: 'hasTls', label: 'TLS 启用', icon: 'fa-certificate' },
    ]

    // ─── 计算属性 ───
    // 是否正在加载
    get loading() {
        return this.infoRequest !== null
    }

    // ─── 方法 ───
    readonly connectionValue = (reading: CaddyMonitorValues) => reading.inFlightRequests

    // 刷新统计，进行中的请求不重复发起
    load(refreshMonitor = true) {
        if (refreshMonitor) {
            void this.monitorRef?.load()
        }
        return this.infoRequest ??= this.loadInfo().finally(() => { this.infoRequest = null })
    }

    // 加载 Caddy 信息，失败时显示空状态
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

    // 统计项的显示值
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
    />
    <div v-if="portal.hasPerm('GET /api/caddy/info')" :class="{ 'border-t border-slate-200/70 pt-3': portal.hasPerm('GET /api/monitor/caddy') }" :aria-busy="loading">
      <div v-if="loading" class="flex items-center gap-2 py-1" role="status">
        <div class="spinner-md"></div>
        <span class="text-slate-400 text-sm">{{ $t('加载中...') }}</span>
      </div>
      <dl v-else-if="info && info.available" class="resource-service-summary">
        <div v-for="card in statCards" :key="card.key">
          <dt><i :class="['fas', card.icon]" aria-hidden="true"></i>{{ $t(card.label) }}</dt>
          <dd>{{ cardValue(card.key) }}</dd>
        </div>
      </dl>
      <p v-else class="text-xs text-amber-700" :title="$t('请确认 Caddy admin api 是否正常运行')" role="status">{{ $t('无法获取 Caddy 信息') }}</p>
    </div>
  </div>
</template>
