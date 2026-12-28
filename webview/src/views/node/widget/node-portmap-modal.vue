<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo, NodeInfo, NodePortMapInfo } from '@/service/types'

import { stringColor } from '@/helper/format'
import { portmapIs, portmapPatch } from '@/helper/portmap'
import { parseContainerPorts } from '@/helper/upstream-targets'

import Combobox from '@/component/combobox.vue'
import BaseModal from '@/component/modal.vue'

interface PortMapTargetOption {
    key: string
    value: string
    container: string
    portLabel: string
    network: string
}

@Component({
    expose: ['show'],
    components: { BaseModal, Combobox },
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
    containers: DockerContainerInfo[] = []
    networkColor = stringColor

    private containerAbort: AbortController | null = null
    private containerVersion = 0
    private loadedNodeId: string | null = null

    // ─── 计算属性 ───
    get canLoadContainers() {
        return this.portal.hasPerm('GET /api/docker/containers')
    }

    get targetOptions(): PortMapTargetOption[] {
        const options: PortMapTargetOption[] = []
        for (const c of this.containers) {
            if (c.state !== 'running') {
                continue
            }
            const network = c.networks?.[0] || '默认'
            const ports = parseContainerPorts(c.ports)
            if (ports.length === 0) {
                options.push({
                    key: `${c.id}:none`,
                    value: `${c.name}:`,
                    container: c.name,
                    portLabel: '',
                    network,
                })
                continue
            }
            for (const p of ports) {
                options.push({
                    key: `${c.id}:${p.port}:${p.proto}`,
                    value: `${c.name}:${p.port}`,
                    container: c.name,
                    portLabel: `${p.port}/${p.proto}`,
                    network,
                })
            }
        }
        return options.sort((a, b) => a.container.localeCompare(b.container) || a.portLabel.localeCompare(b.portLabel))
    }

    filteredTargetOptions(query: string): PortMapTargetOption[] {
        if (!query) {
            return this.targetOptions
        }
        return this.targetOptions.filter(opt =>
            opt.value.toLowerCase().includes(query) ||
            opt.container.toLowerCase().includes(query) ||
            opt.network.toLowerCase().includes(query)
        )
    }

    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.abortContainers()
            this.loadedNodeId = null
        }
    }

    @Watch('nodeId')
    onNodeChange(nextId: string) {
        if (this.isOpen && nextId !== this.loadedNodeId) {
            void this.loadNodeContainers()
        }
    }

    beforeUnmount() {
        this.abortContainers()
    }

    private abortContainers() {
        this.containerAbort?.abort()
        this.containerAbort = null
    }

    async loadNodeContainers() {
        this.abortContainers()
        this.containers = []
        this.loadedNodeId = this.nodeId || null
        if (!this.canLoadContainers || !this.nodeId) {
            return
        }
        const node = this.nodes.find(n => n.id === this.nodeId)
        if (!node || !node.online) {
            return
        }
        const version = ++this.containerVersion
        const controller = new AbortController()
        this.containerAbort = controller
        try {
            const res = await api.nodeContainerList(this.nodeId, controller.signal)
            if (version !== this.containerVersion || !this.isOpen || controller.signal.aborted) {
                return
            }
            this.containers = (res?.payload || []).filter(c => c.state === 'running')
        } catch {
            // 忽略拉取失败，保留手填能力
        }
    }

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
        void this.loadNodeContainers()
    }

    // 只填端口时补全为节点本机回环地址
    normalizeTarget(target: string) {
        const value = target.trim()
        return /^\d+$/.test(value) ? `127.0.0.1:${value}` : value
    }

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
  <BaseModal v-model="isOpen" :title="editing ? $t('编辑转发') : $t('添加转发')" :loading="modalLoading" :confirm-disabled="invalid" :confirm-form="formId" confirm-class="btn-orange">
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
          <button type="button" class="btn-proto" :class="proto === 'tcp' ? 'btn-proto-active' : 'btn-proto-inactive'" @click="proto = 'tcp'">TCP</button>
          <button type="button" class="btn-proto" :class="proto === 'udp' ? 'btn-proto-active' : 'btn-proto-inactive'" @click="proto = 'udp'">UDP</button>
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
        <label :for="canLoadContainers && targetOptions.length > 0 ? undefined : 'portmap-target'" class="form-label">{{ $t('节点目标地址') }} <span class="text-red-500">*</span></label>
        <Combobox
          v-if="canLoadContainers && targetOptions.length > 0"
          v-model="target"
          :aria-label="$t('节点目标地址')"
          :placeholder="$t('选择容器端口或输入 host:port')"
        >
          <template #default="{ query, select, isSelected, optionAttrs }">
            <div class="select-list">
              <button
                v-for="opt in filteredTargetOptions(query)"
                :key="opt.key"
                type="button"
                v-bind="optionAttrs(opt.value, opt.key)"
                class="select-item select-item-primary"
                :style="{ '--select-group-color': networkColor(opt.network) }"
                @click="select(opt.value)"
              >
                <div class="row-icon select-item-icon shrink-0">
                  <i class="fas fa-cube text-xs" aria-hidden="true"></i>
                </div>
                <div class="flex-1 min-w-0">
                  <div class="text-sm font-medium text-slate-700 font-mono truncate">{{ opt.value }}</div>
                  <div class="text-xs text-slate-400 truncate">{{ opt.network === '默认' ? $t('默认') : opt.network }}<template v-if="opt.portLabel"> · {{ opt.portLabel }}</template></div>
                </div>
                <i v-if="isSelected(opt.value)" class="fas fa-check text-primary-500 text-xs shrink-0" aria-hidden="true"></i>
              </button>
            </div>
          </template>
          <template #empty="{ query }">
            <div v-if="filteredTargetOptions(query.toLowerCase()).length === 0" class="select-empty">
              <i class="fas fa-search select-empty-icon" aria-hidden="true"></i>
              <p class="empty-state-description">{{ $t('无匹配容器') }}</p>
            </div>
          </template>
        </Combobox>
        <input v-else id="portmap-target" v-model="target" type="text" maxlength="200" required class="input font-mono" />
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
      <p class="text-amber-700">
        <i class="fas fa-triangle-exclamation mr-1" aria-hidden="true"></i>{{ $t('转发的连接不经过 isrvd 认证，鉴权由目标应用负责；请勿转发无认证的服务') }}
      </p>
    </template>
    <template #confirm-text>{{ editing ? $t('保存') : $t('添加') }}</template>
  </BaseModal>
</template>
