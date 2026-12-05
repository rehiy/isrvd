<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import type { NodeInfo, NodePortMapInfo } from '@/service/types'

import { portmapIs, portmapPatch } from '@/helper/portmap'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class NodePortMapModal extends Vue {
    portal = usePortal()

    @Ref readonly formRef!: HTMLFormElement

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    nodes: NodeInfo[] = []
    // 编辑时保存原规则，用于在最新列表中定位；新增时为 null
    original: NodePortMapInfo | null = null
    nodeId = ''
    name = ''
    proto: 'tcp' | 'udp' = 'tcp'
    bind = '127.0.0.1'
    listen: number | null = null
    target = ''

    // ─── 计算属性 ───
    get editing() {
        return this.original !== null
    }

    get nodeOptions() {
        return this.nodes.filter(node => node.status !== 'revoked')
    }

    get invalid() {
        return !this.nodeId || !this.listen || !this.target.trim()
    }

    // ─── 方法 ───
    show(nodes: NodeInfo[], item?: NodePortMapInfo) {
        this.nodes = nodes
        this.original = item || null
        this.nodeId = item?.node.id || this.nodeOptions[0]?.id || ''
        this.name = item?.name || ''
        this.proto = item?.proto || 'tcp'
        this.bind = item?.bind ?? '127.0.0.1'
        this.listen = item?.listen ?? null
        this.target = item?.target || ''
        this.isOpen = true
    }

    // 只填端口时补全为节点本机回环地址
    normalizeTarget(target: string) {
        const value = target.trim()
        return /^\d+$/.test(value) ? `127.0.0.1:${value}` : value
    }

    async handleConfirm() {
        if (this.invalid || this.modalLoading || !this.formRef.reportValidity()) {
            return
        }
        this.modalLoading = true
        try {
            const entry = {
                name: this.name.trim() || undefined,
                proto: this.proto,
                bind: this.bind.trim(),
                listen: Number(this.listen),
                target: this.normalizeTarget(this.target)
            }
            const original = this.original
            const ok = await portmapPatch(this.nodeId, list => {
                if (!original) {
                    return [...list, entry]
                }
                const index = list.findIndex(f => portmapIs(f, original))
                if (index < 0) {
                    return null
                }
                list[index] = entry
                return list
            })
            if (!ok) {
                this.portal.showNotification('error', this.$t('节点或转发规则已不存在，请刷新后重试'))
            } else {
                this.portal.showNotification('success', this.$t('转发规则已保存'))
                this.isOpen = false
                this.$emit('success')
            }
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(NodePortMapModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="editing ? $t('编辑转发') : $t('添加转发')" :loading="modalLoading" :confirm-disabled="invalid" confirm-class="btn-orange" @confirm="handleConfirm">
    <form ref="formRef" class="space-y-4" @submit.prevent="handleConfirm">
      <button type="submit" class="hidden"></button>
      <p class="text-sm text-slate-600">{{ $t('中控监听指定端口，经隧道连接到节点上的目标地址，支持 TCP 与 UDP。') }}</p>

      <div>
        <label class="block">
          <span class="form-label">{{ $t('所属节点') }} <span class="text-red-500">*</span></span>
          <select v-model="nodeId" :disabled="editing" required class="input">
            <option v-for="node in nodeOptions" :key="node.id" :value="node.id">{{ node.name }}</option>
          </select>
        </label>
      </div>

      <div>
        <label class="form-label">{{ $t('协议') }}</label>
        <div class="flex gap-2">
          <button type="button" class="btn-proto" :class="proto === 'tcp' ? 'btn-proto-active' : 'btn-proto-inactive'" @click="proto = 'tcp'">TCP</button>
          <button type="button" class="btn-proto" :class="proto === 'udp' ? 'btn-proto-active' : 'btn-proto-inactive'" @click="proto = 'udp'">UDP</button>
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <div class="min-w-0">
          <label for="portmap-bind" class="form-label">{{ $t('监听地址') }}</label>
          <input id="portmap-bind" v-model="bind" type="text" placeholder="127.0.0.1" class="input font-mono" />
          <p class="form-help">{{ $t('例如：') }}<code>127.0.0.1</code> / <code>::1</code></p>
        </div>

        <div class="min-w-0">
          <label for="portmap-listen" class="form-label">{{ $t('中控监听端口') }} <span class="text-red-500">*</span></label>
          <input id="portmap-listen" v-model.number="listen" type="number" min="1" max="65535" required class="input" />
          <p class="form-help">{{ $t('例如：') }}<code>20022</code></p>
        </div>
      </div>

      <div>
        <label for="portmap-target" class="form-label">{{ $t('节点目标地址') }} <span class="text-red-500">*</span></label>
        <input id="portmap-target" v-model="target" type="text" maxlength="200" required class="input font-mono" />
        <p class="form-help">{{ $t('host:port；只填端口时默认指向节点本机 127.0.0.1') }} · {{ $t('例如：') }}<code>127.0.0.1:22</code></p>
      </div>

      <div>
        <label class="block">
          <span class="form-label">{{ $t('备注') }}</span>
          <input v-model="name" type="text" maxlength="64" class="input" />
        </label>
        <p class="form-help">{{ $t('如：SSH') }}</p>
      </div>
      <p class="modal-warning">
        <i class="fas fa-triangle-exclamation mr-1" aria-hidden="true"></i>{{ $t('转发的连接不经过 isrvd 认证，鉴权由目标应用负责；请勿转发无认证的服务。') }}
      </p>
    </form>

    <template #confirm-text>{{ editing ? $t('保存') : $t('添加') }}</template>
  </BaseModal>
</template>
