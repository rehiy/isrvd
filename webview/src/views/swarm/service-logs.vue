<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { LogStream } from '@/helper/log'

import LogControls from '@/component/log-controls.vue'
import LogOutput from '@/component/log-output.vue'

@Component({ components: { LogControls, LogOutput } })
class ServiceLogs extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    serviceName = ''
    logs = new LogStream()

    get serviceId() {
        return this.$route.params.id as string
    }

    // ─── 方法 ───
    activeTab() {
        return this.$route.name
    }

    switchTab(name: string) {
        this.$router.push({ name, params: { id: this.serviceId } })
    }

    startStream() {
        this.logs.start(
            `swarm/service/${encodeURIComponent(this.serviceId)}/logs`,
            this.portal.token ?? '',
            message => this.portal.showNotification('error', message)
        )
    }

    async mounted() {
        this.startStream()
        if (this.portal.hasPerm('GET /api/swarm/service/:id')) {
            const res = await api.swarmServiceInspect(this.serviceId)
            this.serviceName = res.payload?.name || ''
        }
    }

    beforeUnmount() {
        this.logs.stop()
    }
}

export default toNative(ServiceLogs)
</script>

<template>
  <div class="page page-viewport">
    <!-- Toolbar -->
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="title-group">
          <div class="page-icon bg-emerald-500 flex-shrink-0">
            <i class="fas fa-cubes text-white"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ serviceName || $t('服务日志') }}</h1>
            <p class="text-xs text-slate-600 font-mono truncate max-w-xs">{{ serviceId }}</p>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <div class="tab-group">
            <button v-if="portal.hasPerm('GET /api/swarm/service/:id')" :class="['tab-btn', activeTab() === 'swarm-service' ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="switchTab('swarm-service')">
              <i class="fas fa-circle-info"></i><span>{{ $t('详情') }}</span>
            </button>
            <button v-if="portal.hasPerm('GET /api/swarm/service/:id/logs')" :class="['tab-btn', activeTab() === 'swarm-service-logs' ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="switchTab('swarm-service-logs')">
              <i class="fas fa-file-lines"></i><span>{{ $t('日志') }}</span>
            </button>
          </div>
          <LogControls :tail="logs.tail" :active="logs.active" @tail-change="logs.setTail($event, startStream)" @toggle="logs.toggle(startStream)" />
        </div>
      </div>
      <!-- 移动端 -->
      <div class="block md:hidden">
        <div class="flex items-center justify-between mb-3">
          <div class="title-group flex-1">
            <div class="page-icon bg-emerald-500">
              <i class="fas fa-cubes text-white"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ serviceName || $t('服务日志') }}</h1>
              <p class="text-xs text-slate-600 font-mono truncate">{{ serviceId.slice(0, 12) }}</p>
            </div>
          </div>
          <div class="action-group-sm">
            <LogControls :tail="logs.tail" :active="logs.active" mobile @tail-change="logs.setTail($event, startStream)" @toggle="logs.toggle(startStream)" />
          </div>
        </div>
        <div class="tab-group">
          <button v-if="portal.hasPerm('GET /api/swarm/service/:id')" :class="['tab-btn', activeTab() === 'swarm-service' ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="switchTab('swarm-service')">
            <i class="fas fa-circle-info"></i><span>{{ $t('详情') }}</span>
          </button>
          <button v-if="portal.hasPerm('GET /api/swarm/service/:id/logs')" :class="['tab-btn', activeTab() === 'swarm-service-logs' ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']" @click="switchTab('swarm-service-logs')">
            <i class="fas fa-file-lines"></i><span>{{ $t('日志') }}</span>
          </button>
        </div>
      </div>
    </div>

    <LogOutput :content="logs.content" :active="logs.active" :truncated="logs.truncated" />
  </div>
</template>
