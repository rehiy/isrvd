<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo } from '@/service/types'

import { LogStream } from '@/helper/log'

import LogControls from '@/component/log-controls.vue'
import LogOutput from '@/component/log-output.vue'

import ContainerTabs from '@/views/docker/widget/container-tabs.vue'

@Component({
    components: { ContainerTabs, LogControls, LogOutput }
})
class ContainerLogs extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    container: DockerContainerInfo | null = null
    logs = new LogStream()
    private destroyed = false

    get containerId() {
        return this.$route.params.id as string
    }

    get canReadLogs() {
        return this.portal.hasPerm('GET /api/docker/container/:id/logs')
    }

    // ─── 方法 ───
    async loadContainer() {
        const id = this.containerId
        const res = await api.dockerContainerList(true, { id: [id] })
        if (this.destroyed || id !== this.containerId) {
            return
        }
        this.container = (res.payload || []).find((c: DockerContainerInfo) => c.id === id) ?? null
    }

    async loadLogs() {
        if (!this.canReadLogs) {
            return
        }
        await this.logs.load(async signal => (await api.dockerContainerLogs(this.containerId, this.logs.tail, signal)).payload?.logs || [])
    }

    startStream() {
        this.logs.start(
            `docker/container/${encodeURIComponent(this.containerId)}/logs/stream`,
            this.portal.token ?? '',
            message => this.portal.showNotification('error', message)
        )
    }

    handleTailChange(tail: string) {
        this.logs.reloadTail(tail, this.loadLogs, this.startStream)
    }

    // ─── 生命周期 ───
    async mounted() {
        this.loadLogs()
        if (this.portal.hasPerm('GET /api/docker/containers')) {
            await this.loadContainer()
        }
    }

    beforeUnmount() {
        this.destroyed = true
        this.logs.stop()
    }
}

export default toNative(ContainerLogs)
</script>

<template>
  <div class="page page-viewport">
    <!-- Toolbar -->
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop">
        <div class="title-group flex-1">
          <div :class="['page-icon', container?.state === 'running' ? 'bg-emerald-400' : 'bg-slate-400']">
            <i class="fas fa-file-lines text-white text-sm"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('容器日志') }}</h1>
            <p class="text-xs text-slate-500 font-mono truncate max-w-xs">{{ container ? `${container.name || container.id} · ${container.image}` : containerId }}</p>
          </div>
        </div>
        <div class="action-group">
          <ContainerTabs :container-id="containerId" />
          <LogControls :logs="logs" :can-refresh="canReadLogs" :can-stream="portal.hasPerm('GET /api/docker/container/:id/logs/stream')" @tail-change="handleTailChange" @refresh="loadLogs" @start="startStream" @stop="logs.stop()" />
        </div>
      </div>
      <!-- 移动端 -->
      <div class="block md:hidden">
        <div class="flex items-center justify-between mb-3">
          <div class="title-group flex-1">
            <div :class="['page-icon', container?.state === 'running' ? 'bg-emerald-400' : 'bg-slate-400']">
              <i class="fas fa-file-lines text-white text-sm"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ $t('容器日志') }}</h1>
              <p class="text-xs text-slate-500 font-mono truncate">{{ container ? `${container.name || container.id} · ${container.image}` : containerId }}</p>
            </div>
          </div>
          <div class="action-group-sm">
            <LogControls :logs="logs" :can-refresh="canReadLogs" :can-stream="portal.hasPerm('GET /api/docker/container/:id/logs/stream')" mobile @tail-change="handleTailChange" @refresh="loadLogs" @start="startStream" @stop="logs.stop()" />
          </div>
        </div>
        <ContainerTabs :container-id="containerId" />
      </div>
    </div>

    <LogOutput :logs="logs" />
  </div>
</template>
