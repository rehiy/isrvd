<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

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
    @Setup(useId) readonly formId!: string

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
    // 是否为编辑模式
    get editing() {
        return this.original !== null
    }

    // 可选节点，排除已吊销的
    get nodeOptions() {
        return this.nodes.filter(node => node.status !== 'revoked')
    }

    // 必填项是否未填写
    get invalid() {
        return !this.nodeId || !this.listen || !this.target.trim()
    }

    // ─── 方法 ───
    // 打开弹窗，传入规则时为编辑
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

    // 新增或更新转发规则，待编辑规则已不存在时提示刷新。
    async handleConfirm() {
        if (this.modalLoading || this.invalid) {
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
  <BaseModal v-model="isOpen" :title="editing ? $t('编辑转发') : $t('添加转发')" :loading="modalLoading" :confirm-disabled="invalid" :confirm-form="formId" confirm-class="btn-orange" footer-note-tone="warning">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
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
          <button type="button" class="btn-choice" :class="proto === 'tcp' ? 'btn-choice-active' : 'btn-choice-inactive'" @click="proto = 'tcp'">TCP</button>
          <button type="button" class="btn-choice" :class="proto === 'udp' ? 'btn-choice-active' : 'btn-choice-inactive'" @click="proto = 'udp'">UDP</button>
        </div>
      </div>

      <div class="form-grid form-grid-sm">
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
    </form>

    <template #footer-note>
      {{ $t('转发的连接不经过 isrvd 认证，鉴权由目标应用负责；请勿转发无认证的服务') }}
    </template>
    <template #confirm-text>{{ editing ? $t('保存') : $t('添加') }}</template>
  </BaseModal>
</template>
