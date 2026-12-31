<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo } from '@/service/types'

import { LogStream } from '@/helper/log'

import DetailToolbar from '@/component/detail-toolbar.vue'
import LogControls from '@/component/log-controls.vue'
import LogOutput from '@/component/log-output.vue'
import ResourceTabs from '@/component/resource-tabs.vue'

@Component({
    components: { DetailToolbar, LogControls, LogOutput, ResourceTabs }
})
class ContainerLogs extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    container: DockerContainerInfo | null = null
    logs = new LogStream()
    private destroyed = false

    // 当前路由中的容器 ID
    get containerId() {
        return this.$route.params.id as string
    }

    // ─── 方法 ───
    // 加载容器信息，忽略已离开页面的响应
    async loadContainer() {
        const id = this.containerId
        const res = await api.dockerContainerList(true, { id: [id] })
        if (this.destroyed || id !== this.containerId) {
            return
        }
        this.container = (res.payload || []).find((c: DockerContainerInfo) => c.id === id) ?? null
    }

    // 开始接收日志
    startStream() {
        this.logs.start(
            `docker/container/${encodeURIComponent(this.containerId)}/logs`,
            this.portal.token ?? '',
            message => this.portal.showNotification('error', message)
        )
    }

    // ─── 生命周期 ───
    async mounted() {
        this.startStream()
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
    <DetailToolbar
      icon="fa-file-lines" :icon-class="container?.state === 'running' ? 'bg-emerald-400' : 'bg-slate-400'"
      :title="$t('容器日志')" :subtitle="container ? `${container.name || container.id} · ${container.image}` : containerId"
    >
      <template #tabs>
        <ResourceTabs resource="container" :resource-id="containerId" />
      </template>
      <template #actions="{ mobile }">
        <LogControls :tail="logs.tail" :active="logs.active" :mobile="mobile" @tail-change="logs.setTail($event, startStream)" @toggle="logs.toggle(startStream)" />
      </template>
    </DetailToolbar>

    <LogOutput :content="logs.content" :active="logs.active" :truncated="logs.truncated" />
  </div>
</template>
