<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import type { DockerContainerInfo } from '@/service/types'

import { NODE_LIST_PERM } from '@/helper/node'

import ApisixOverview from './widget/apisix.vue'
import CaddyOverview from './widget/caddy.vue'
import DockerOverview from './widget/docker.vue'
import NodeResources from './widget/nodes.vue'
import SwarmOverview from './widget/swarm.vue'
import SystemOverview from './widget/system.vue'
import WorkloadsOverview from './widget/workloads.vue'

@Component({
    components: { SystemOverview, ApisixOverview, CaddyOverview, DockerOverview, SwarmOverview, WorkloadsOverview, NodeResources }
})
class Overview extends Vue {
    portal = usePortal()
    dockerVersion = ''
    apisixVersion = ''
    caddyVersion = ''
    selfContainer: DockerContainerInfo | null = null
    readonly monitorRanges = [{ label: '5分钟', seconds: 300 }, { label: '1小时', seconds: 3600 }, { label: '6小时', seconds: 21600 }]
    apisixRange = 300
    caddyRange = 300

    // ─── Refs ───
    @Ref readonly systemRef!: InstanceType<typeof SystemOverview>
    @Ref readonly apisixRef!: InstanceType<typeof ApisixOverview>
    @Ref readonly caddyRef!: InstanceType<typeof CaddyOverview>
    @Ref readonly dockerRef!: InstanceType<typeof DockerOverview>
    @Ref readonly swarmRef!: InstanceType<typeof SwarmOverview>
    @Ref readonly nodesRef!: InstanceType<typeof NodeResources>
    @Ref readonly workloadsRef!: InstanceType<typeof WorkloadsOverview>

    // ─── 计算属性 ───
    get canViewApisix() {
        return [
            'GET /api/monitor/apisix',
            'GET /api/apisix/routes',
            'GET /api/apisix/consumers',
            'GET /api/apisix/upstreams',
            'GET /api/apisix/plugin-configs',
            'GET /api/apisix/ssls',
            'GET /api/apisix/whitelist',
        ].some(permission => this.portal.hasPerm(permission))
    }

    get canViewHost() {
        return this.portal.hasPerm('GET /api/monitor/host')
    }

    get canViewWorkloads() {
        return this.portal.hasPerm('GET /api/docker/containers')
    }

    get canViewNodes() {
        return this.portal.initialized && this.portal.hasPerm(NODE_LIST_PERM)
    }

    get canViewCaddy() {
        return this.portal.hasPerm('GET /api/caddy/info') || this.portal.hasPerm('GET /api/monitor/caddy')
    }

    get hasAnyBlock() {
        return (
            this.canViewApisix ||
            this.canViewCaddy ||
            this.canViewWorkloads ||
            this.portal.hasPerm('GET /api/docker/info') ||
            this.portal.hasPerm('GET /api/swarm/info') ||
            this.canViewHost
        )
    }

    // ─── 方法 ───
    refreshing = false

    async refreshAll() {
        if (this.refreshing) {
            return
        }
        this.refreshing = true
        try {
            void this.nodesRef?.load()
            await Promise.allSettled([
                this.systemRef?.load(), this.apisixRef?.load(), this.caddyRef?.load(),
                this.dockerRef?.load(), this.swarmRef?.load(), this.workloadsRef?.load(),
            ])
        } finally {
            this.refreshing = false
        }
    }
}

export default toNative(Overview)
</script>

<template>
  <div class="page resource-page">
    <!-- 页面标题栏 -->
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-primary-500">
            <i class="fas fa-gauge-high text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('资源概览') }}</h1>
            <p class="title-subtitle">{{ $t('主机指标与容器运行状态') }}</p>
          </div>
        </div>
        <button class="btn btn-secondary" :disabled="refreshing" :aria-busy="refreshing" @click="refreshAll">
          <i :class="refreshing ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('刷新') }}
        </button>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile">
        <div class="title-group flex-1">
          <div class="page-icon bg-primary-500">
            <i class="fas fa-gauge-high text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('资源概览') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('主机指标与容器运行状态') }}</p>
          </div>
        </div>
        <button class="btn btn-secondary btn-square" :title="$t('刷新')" :disabled="refreshing" :aria-busy="refreshing" @click="refreshAll">
          <i :class="['fas text-sm', refreshing ? 'fa-spinner fa-spin' : 'fa-rotate']" aria-hidden="true"></i>
        </button>
      </div>
    </div>

    <div class="card-body space-y-4">
      <!-- 系统信息区块 -->
      <SystemOverview v-if="canViewHost" ref="systemRef" :self-container="canViewWorkloads ? selfContainer : null">
        <template v-if="canViewNodes" #summary="{ reading, network }">
          <NodeResources ref="nodesRef" :current-reading="reading" :network="network" />
        </template>
      </SystemOverview>

      <section v-if="canViewWorkloads || portal.hasPerm('GET /api/docker/info')" class="card resource-panel resource-service-docker">
        <WorkloadsOverview v-if="canViewWorkloads" ref="workloadsRef" :version="portal.hasPerm('GET /api/docker/info') ? dockerVersion : ''" @self-container="selfContainer = $event" />
        <div v-else class="resource-section-heading mb-4 flex-wrap">
          <span class="row-icon resource-service-icon"><i class="fab fa-docker"></i></span>
          <h2 class="resource-section-title">{{ $t('Docker 服务') }}</h2>
          <span v-if="dockerVersion" class="badge-xs badge-muted break-all">{{ dockerVersion }}</span>
        </div>
        <div v-if="portal.hasPerm('GET /api/docker/info')" :class="{ 'mt-4 border-t border-slate-200/70 pt-3': canViewWorkloads }">
          <DockerOverview ref="dockerRef" :compact="canViewWorkloads" @version="dockerVersion = $event" />
        </div>
      </section>

      <!-- Swarm 概览区块 -->
      <section v-if="portal.hasPerm('GET /api/swarm/info')" class="card resource-panel resource-service-swarm">
        <SwarmOverview ref="swarmRef" />
      </section>

      <!-- APISIX 概览区块 -->
      <section v-if="canViewApisix" class="card resource-panel resource-service-apisix">
        <div class="resource-section-heading mb-4 flex-wrap">
          <span class="row-icon resource-service-icon"><i class="fas fa-route"></i></span>
          <h2 class="resource-section-title">{{ $t('APISIX 网关') }}</h2>
          <span v-if="apisixVersion && portal.hasPerm('GET /api/monitor/apisix')" class="badge-xs badge-muted break-all">{{ apisixVersion }}</span>
          <div v-if="portal.hasPerm('GET /api/monitor/apisix')" class="tab-group ml-auto shrink-0" role="group" :aria-label="$t('时间范围')">
            <button v-for="item in monitorRanges" :key="item.seconds" type="button" :class="['tab-btn', apisixRange === item.seconds ? 'tab-btn-active' : 'tab-btn-inactive']" :aria-pressed="apisixRange === item.seconds" @click="apisixRange = item.seconds">
              {{ $t(item.label) }}
            </button>
          </div>
        </div>
        <ApisixOverview ref="apisixRef" :range="apisixRange" @version="apisixVersion = $event" />
      </section>

      <!-- Caddy 概览区块 -->
      <section v-if="canViewCaddy" class="card resource-panel resource-service-caddy">
        <div class="resource-section-heading mb-4 flex-wrap">
          <span class="row-icon resource-service-icon"><i class="fas fa-shield"></i></span>
          <h2 class="resource-section-title">{{ $t('Caddy 网关') }}</h2>
          <span v-if="caddyVersion && portal.hasPerm('GET /api/monitor/caddy')" class="badge-xs badge-muted break-all">{{ caddyVersion }}</span>
          <div v-if="portal.hasPerm('GET /api/monitor/caddy')" class="tab-group ml-auto shrink-0" role="group" :aria-label="$t('时间范围')">
            <button v-for="item in monitorRanges" :key="item.seconds" type="button" :class="['tab-btn', caddyRange === item.seconds ? 'tab-btn-active' : 'tab-btn-inactive']" :aria-pressed="caddyRange === item.seconds" @click="caddyRange = item.seconds">
              {{ $t(item.label) }}
            </button>
          </div>
        </div>
        <CaddyOverview ref="caddyRef" :range="caddyRange" @version="caddyVersion = $event" />
      </section>
    </div>

    <!-- 无可查看模块时的空状态 -->
    <div v-if="!hasAnyBlock" class="flex flex-col items-center justify-center py-16 text-slate-400">
      <i class="fas fa-lock text-4xl mb-4"></i>
      <p class="text-sm font-medium">{{ $t('暂无可查看的模块') }}</p>
    </div>
  </div>
</template>
