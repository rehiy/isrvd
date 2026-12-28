<script lang="ts">
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixInfo, ApisixMonitorValues } from '@/service/types'

import HttpMonitor from './http-monitor.vue'

@Component({ components: { HttpMonitor } })
class ApisixOverview extends Vue {
    portal = usePortal()
    @Prop({ type: Number, required: true }) readonly range!: number
    @Ref readonly monitorRef!: InstanceType<typeof HttpMonitor>

    readonly inspectMonitor = api.monitorApisixInspect
    readonly connectionValue = (reading: ApisixMonitorValues) => reading.activeConnections

    // ─── 数据属性 ───
    info: Partial<ApisixInfo> | null = null
    monitorVersion = ''
    private infoRequest: Promise<void> | null = null

    get version() {
        return this.portal.hasPerm('GET /api/monitor/apisix') ? this.monitorVersion : ''
    }

    get loading() {
        return this.infoRequest !== null
    }

    readonly statCards = [
        { key: 'routes', permission: 'GET /api/apisix/routes', label: '路由总数', icon: 'fa-route' },
        { key: 'routesEnabled', permission: 'GET /api/apisix/routes', label: '启用路由', icon: 'fa-toggle-on' },
        { key: 'routesDisabled', permission: 'GET /api/apisix/routes', label: '停用路由', icon: 'fa-toggle-off' },
        { key: 'upstreams', permission: 'GET /api/apisix/upstreams', label: '上游总数', icon: 'fa-server' },
        { key: 'routesWithInlineUpstream', permission: 'GET /api/apisix/routes', label: '直连上游', icon: 'fa-diagram-project' },
        { key: 'ssl', permission: 'GET /api/apisix/ssls', label: 'SSL 证书', icon: 'fa-lock' },
        { key: 'sslEnabled', permission: 'GET /api/apisix/ssls', label: '启用 SSL', icon: 'fa-certificate' },
        { key: 'consumers', permission: 'GET /api/apisix/consumers', label: '消费者总数', icon: 'fa-user-tag' },
        { key: 'pluginConfigs', permission: 'GET /api/apisix/plugin-configs', label: '插件配置', icon: 'fa-puzzle-piece' },
        { key: 'whitelist', permission: 'GET /api/apisix/whitelist', label: '访问授权', icon: 'fa-shield-halved' },
    ]

    get visibleStatCards() {
        return this.statCards.filter(card => this.portal.hasPerm(card.permission))
    }

    // ─── 方法 ───
    load(refreshMonitor = true) {
        if (refreshMonitor) {
            void this.monitorRef?.load()
        }
        if (!this.visibleStatCards.length) {
            return
        }
        return this.infoRequest ??= this.loadInfo().finally(() => { this.infoRequest = null })
    }

    private async loadInfo() {
        try {
            const signal = AbortSignal.timeout(10_000)
            const info: Partial<ApisixInfo> = {}
            const requests: Promise<void>[] = []

            if (this.portal.hasPerm('GET /api/apisix/routes')) {
                requests.push(api.apisixRouteList(signal).then(({ payload }) => {
                    const routes = payload || []
                    info.routes = routes.length
                    info.routesEnabled = routes.filter(route => route.status !== 0).length
                    info.routesDisabled = info.routes - info.routesEnabled
                    info.routesWithInlineUpstream = routes.filter(route => Boolean(route.upstream)).length
                }))
            }
            if (this.portal.hasPerm('GET /api/apisix/consumers')) {
                requests.push(api.apisixConsumerList(signal).then(({ payload }) => {
                    info.consumers = payload?.length ?? 0
                }))
            }
            if (this.portal.hasPerm('GET /api/apisix/upstreams')) {
                requests.push(api.apisixUpstreamList(signal).then(({ payload }) => {
                    info.upstreams = payload?.length ?? 0
                }))
            }
            if (this.portal.hasPerm('GET /api/apisix/plugin-configs')) {
                requests.push(api.apisixPluginConfigList(signal).then(({ payload }) => {
                    info.pluginConfigs = payload?.length ?? 0
                }))
            }
            if (this.portal.hasPerm('GET /api/apisix/ssls')) {
                requests.push(api.apisixSSLList(signal).then(({ payload }) => {
                    const ssls = payload || []
                    info.ssl = ssls.length
                    info.sslEnabled = ssls.filter(ssl => ssl.status !== 0).length
                }))
            }
            if (this.portal.hasPerm('GET /api/apisix/whitelist')) {
                requests.push(api.apisixWhitelistInspect(signal).then(({ payload }) => {
                    info.whitelist = payload?.length ?? 0
                }))
            }

            const results = await Promise.allSettled(requests)
            this.info = results.some(result => result.status === 'rejected') ? null : info
        } catch {
            this.info = null
        }
    }

    // ─── 生命周期 ───
    mounted() {
        this.load(false)
    }
}

export default toNative(ApisixOverview)
</script>

<template>
  <div class="space-y-4">
    <HttpMonitor
      v-if="portal.hasPerm('GET /api/monitor/apisix')"
      ref="monitorRef"
      chart-prefix="apisix"
      color="#ea580c"
      request-label="请求速率"
      connection-label="活动连接"
      :connection-value="connectionValue"
      :inspect="inspectMonitor"
      :range="range"
      @version="monitorVersion = $event"
    >
      <template #details="{ reading }">
        <p v-if="'healthyUpstreams' in reading && 'unhealthyUpstreams' in reading" class="text-xs text-slate-500">
          {{ $t('健康上游') }} {{ reading.healthyUpstreams }} / {{ $t('异常上游') }} {{ reading.unhealthyUpstreams }}
        </p>
      </template>
    </HttpMonitor>
    <div v-if="visibleStatCards.length || version" :class="{ 'border-t border-slate-200/70 pt-3': portal.hasPerm('GET /api/monitor/apisix') }" :aria-busy="loading">
      <div v-if="loading" class="flex items-center gap-2 py-1" role="status">
        <div class="spinner-md"></div>
        <span class="text-slate-400 text-sm">{{ $t('加载中...') }}</span>
      </div>
      <p v-else-if="visibleStatCards.length && !info" class="text-xs text-amber-700" :title="$t('请确认 APISIX 服务是否正常运行')" role="status">{{ $t('无法获取 APISIX 信息') }}</p>
      <dl v-if="version || (!loading && info)" class="resource-service-summary">
        <template v-if="!loading && info">
          <div v-for="card in visibleStatCards" :key="card.key">
            <dt><i :class="['fas', card.icon]" aria-hidden="true"></i>{{ $t(card.label) }}</dt>
            <dd>{{ info[card.key] ?? 0 }}</dd>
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
