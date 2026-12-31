<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

// 各类资源的详情页签，name 为路由名
const RESOURCE_TABS = {
    container: [
        { name: 'docker-container', label: '详情', icon: 'fa-circle-info', permission: 'GET /api/docker/container/:id' },
        { name: 'docker-container-stats', label: '性能', icon: 'fa-chart-line', permission: 'GET /api/docker/container/:id/stats' },
        { name: 'docker-container-logs', label: '日志', icon: 'fa-file-lines', permission: 'GET /api/docker/container/:id/logs' }
    ],
    service: [
        { name: 'swarm-service', label: '详情', icon: 'fa-circle-info', permission: 'GET /api/swarm/service/:id' },
        { name: 'swarm-service-logs', label: '日志', icon: 'fa-file-lines', permission: 'GET /api/swarm/service/:id/logs' }
    ]
}

@Component
class ResourceTabs extends Vue {
    portal = usePortal()

    @Prop({ type: String, required: true }) readonly resource!: keyof typeof RESOURCE_TABS
    @Prop({ type: String, required: true }) readonly resourceId!: string

    // 有权访问的详情标签
    get visibleTabs() {
        return RESOURCE_TABS[this.resource].filter(tab => this.portal.hasPerm(tab.permission))
    }
}

export default toNative(ResourceTabs)
</script>

<template>
  <div v-if="visibleTabs.length" class="tab-group">
    <router-link v-for="tab in visibleTabs" :key="tab.name" :to="{ name: tab.name, params: { id: resourceId } }" :class="['tab-btn', $route.name === tab.name ? 'tab-btn-active text-emerald-600' : 'tab-btn-inactive']">
      <i :class="['fas', tab.icon]" aria-hidden="true"></i><span>{{ $t(tab.label) }}</span>
    </router-link>
  </div>
</template>
