<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import type { NodeInfo } from '@/service/types'

@Component
class ChannelStatus extends Vue {
    @Prop({ type: Object, required: true }) readonly node!: NodeInfo
    @Prop({ type: Boolean, default: false }) readonly businessOnly!: boolean

    // 通道独立显示，节点在线状态由控制连接决定。
    get rows() {
        const labels = { control: '控制面', interactive: '交互文件', business: '业务转发' } as const
        const states = {
            online: '在线', limited: '并发已满', connecting: '等待连接',
            disconnected: '连接中断', unsupported: '请升级节点'
        }
        const kinds = Object.keys(labels) as Array<keyof typeof labels>
        return kinds.filter(kind => !this.businessOnly || kind === 'business').map(kind => {
            const channel = this.node.channels?.[kind]
            const checked = channel?.checked ? new Date(channel.checked).toLocaleTimeString() : ''
            const state = channel ? states[channel.state] : this.node.online ? '不支持通道隔离' : '未启用'
            return {
                kind, checked, label: this.$t(labels[kind]), state: this.$t(state),
                warning: this.node.online && channel?.state !== 'online',
                usage: channel?.limit ? `${channel.active}/${channel.limit}` : ''
            }
        })
    }
}

export default toNative(ChannelStatus)
</script>

<template>
  <div class="text-xs mt-1 space-y-1">
    <div v-for="row in rows" :key="row.kind" class="flex items-center gap-2" :class="row.warning ? 'text-amber-600' : 'text-slate-500'">
      <span>{{ row.label }}</span>
      <span>{{ row.state }}</span>
      <span v-if="row.usage" class="tabular-nums">{{ row.usage }}</span>
      <time v-if="row.checked" class="tabular-nums" :title="$t('最近检查')">{{ row.checked }}</time>
    </div>
  </div>
</template>
