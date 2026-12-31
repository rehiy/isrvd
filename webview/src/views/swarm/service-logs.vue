<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { LogStream } from '@/helper/log'

import DetailToolbar from '@/component/detail-toolbar.vue'
import LogControls from '@/component/log-controls.vue'
import LogOutput from '@/component/log-output.vue'
import ResourceTabs from '@/component/resource-tabs.vue'

@Component({ components: { DetailToolbar, LogControls, LogOutput, ResourceTabs } })
class ServiceLogs extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    serviceName = ''
    logs = new LogStream()

    // 当前路由中的服务 ID
    get serviceId() {
        return this.$route.params.id as string
    }

    // 开始接收日志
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
    <DetailToolbar
      icon="fa-cubes" icon-class="bg-emerald-500"
      :title="serviceName || $t('服务日志')" :subtitle="serviceId"
    >
      <template #tabs>
        <ResourceTabs resource="service" :resource-id="serviceId" />
      </template>
      <template #actions="{ mobile }">
        <LogControls :tail="logs.tail" :active="logs.active" :mobile="mobile" @tail-change="logs.setTail($event, startStream)" @toggle="logs.toggle(startStream)" />
      </template>
    </DetailToolbar>

    <LogOutput :content="logs.content" :active="logs.active" :truncated="logs.truncated" />
  </div>
</template>
