<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { NodeInfo } from '@/service/types'

@Component({ emits: ['edit', 'upgrade', 'success'] })
class NodeActions extends Vue {
    portal = usePortal()

    @Prop({ type: Object, default: undefined }) readonly node?: NodeInfo
    @Prop({ type: Boolean, default: false }) readonly upgradable!: boolean
    @Prop({ type: Boolean, default: false }) readonly compact!: boolean

    // 确认后吊销节点令牌并断开连接。
    revoke(node: NodeInfo) {
        this.portal.showConfirm({
            title: this.$t('吊销节点'),
            message: this.$t('确定要吊销节点 <strong class="text-slate-900">{0}</strong> 吗？吊销后令牌立即失效并断开连接，需要删除后重新注册才能再次接入。', node.name),
            icon: 'fa-ban',
            iconColor: 'amber',
            confirmText: this.$t('确认吊销'),
            danger: true,
            onConfirm: async () => {
                await api.nodeRevoke(node.id)
                this.portal.showNotification('success', this.$t('节点已吊销'))
                this.$emit('success')
            }
        })
    }

    // 确认后删除节点。
    remove(node: NodeInfo) {
        this.portal.showConfirm({
            title: this.$t('删除节点'),
            message: this.$t('确定要删除节点 <strong class="text-slate-900">{0}</strong> 吗？在线的节点会被立即断开。', node.name),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.nodeDelete(node.id)
                this.portal.showNotification('success', this.$t('节点已删除'))
                this.$emit('success')
            }
        })
    }
}

export default toNative(NodeActions)
</script>

<template>
  <div :class="compact ? 'table-actions' : 'card-actions'">
    <button v-if="upgradable" type="button" class="btn-icon btn-icon-slate" :title="$t('检查更新')" :aria-label="$t('检查更新')" @click="$emit('upgrade')">
      <i class="fas fa-circle-up text-xs"></i><span v-if="!compact" class="text-xs ml-1">{{ $t('检查更新') }}</span>
    </button>
    <button v-if="node && portal.hasPerm('PUT /api/node/:id')" class="btn-icon btn-icon-blue" :title="$t('重命名')" :aria-label="$t('重命名')" @click="$emit('edit', node)">
      <i class="fas fa-pen-to-square text-xs" aria-hidden="true"></i><span v-if="!compact" class="text-xs ml-1">{{ $t('重命名') }}</span>
    </button>
    <button v-if="node && node.status !== 'revoked' && portal.hasPerm('POST /api/node/:id/revoke')" class="btn-icon btn-icon-amber" :title="$t('吊销')" :aria-label="$t('吊销')" @click="revoke(node)">
      <i class="fas fa-ban text-xs"></i><span v-if="!compact" class="text-xs ml-1">{{ $t('吊销') }}</span>
    </button>
    <button v-if="node && portal.hasPerm('DELETE /api/node/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" :aria-label="$t('删除')" @click="remove(node)">
      <i class="fas fa-trash text-xs"></i><span v-if="!compact" class="text-xs ml-1">{{ $t('删除') }}</span>
    </button>
  </div>
</template>
