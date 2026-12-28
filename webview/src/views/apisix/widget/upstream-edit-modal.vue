<script lang="ts">
import { Component, Ref, Watch, toNative, Vue } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type {
    ApisixRouteUpstreamFormNode,
    ApisixUpstream,
    ApisixUpstreamCreate,
    ApisixUpstreamHashOn,
    ApisixUpstreamNode,
    ApisixUpstreamPassHost,
    ApisixUpstreamScheme,
    ApisixUpstreamType,
    ApisixUpstreamUpdate
} from '@/service/types'

import { hasUpstreamTimeout, normalizeUpstreamFormNodes, normalizeUpstreamScheme, normalizeUpstreamType, UPSTREAM_SCHEME_OPTIONS, upstreamAdvancedSummary, upstreamHostError } from '@/helper/apisix'
import { defaultPortForHost, findTargetPortsByHost, loadUpstreamTargets } from '@/helper/upstream-targets'
import type { UpstreamTarget } from '@/helper/upstream-targets'

import ContainerPortSelect from '@/component/docker/container-port-select.vue'
import BaseModal from '@/component/modal.vue'
import UpstreamTargetSelect from '@/component/upstream/upstream-target-select.vue'

import TimeoutFields from './timeout-fields.vue'
import UpstreamHostFields from './upstream-host-fields.vue'

const UPSTREAM_TYPE_OPTIONS: Array<{ value: ApisixUpstreamType; label: string; desc: string }> = [
    { value: 'roundrobin', label: 'roundrobin', desc: '加权轮询' },
    { value: 'chash', label: 'chash', desc: '一致性哈希' },
    { value: 'ewma', label: 'ewma', desc: '最小延迟' },
    { value: 'least_conn', label: 'least_conn', desc: '最少连接' }
]

const HASH_ON_OPTIONS: Array<{ value: ApisixUpstreamHashOn; label: string; keyPlaceholder: string; keyHint: string }> = [
    { value: 'vars', label: '变量', keyPlaceholder: '请输入 Hash Key（可选）', keyHint: '按 NGINX 变量取值，例如：remote_addr' },
    { value: 'header', label: '请求头', keyPlaceholder: '请输入 Hash Key（可选）', keyHint: '按请求头名称取值，例如：X-User-ID' },
    { value: 'cookie', label: 'Cookie', keyPlaceholder: '请输入 Hash Key（可选）', keyHint: '按 Cookie 名称取值，例如：session_id' },
    { value: 'consumer', label: 'Consumer', keyPlaceholder: '无需填写', keyHint: '按 APISIX Consumer 取值，通常无需 key' },
    { value: 'vars_combinations', label: '变量组合', keyPlaceholder: '请输入 Hash Key（可选）', keyHint: '按多个变量组合取值，例如：remote_addr,uri' }
]

interface UpstreamRow extends ApisixRouteUpstreamFormNode {
    isNew?: boolean
}

const createNode = (): UpstreamRow => ({ host: '', port: '', weight: 1, isNew: true })

const defaultFormData = () => ({
    id: '',
    name: '',
    desc: '',
    type: 'roundrobin' as ApisixUpstreamType,
    scheme: 'http' as ApisixUpstreamScheme,
    pass_host: 'pass' as ApisixUpstreamPassHost,
    upstream_host: '',
    hash_on: 'vars' as ApisixUpstreamHashOn,
    key: 'remote_addr',
    nodes: [createNode()],
    timeout_connect: '' as string | number,
    timeout_send: '' as string | number,
    timeout_read: '' as string | number
})

@Component({
    expose: ['show'],
    components: { BaseModal, ContainerPortSelect, TimeoutFields, UpstreamHostFields, UpstreamTargetSelect },
    emits: ['success']
})
class UpstreamEditModal extends Vue {
    portal = usePortal()
    isOpen = false
    modalLoading = false
    isEditMode = false
    showAdvanced = false
    @Ref readonly upstreamHostRef!: InstanceType<typeof UpstreamHostFields>
    formData = defaultFormData()
    upstreamTargets: UpstreamTarget[] = []
    gatewayKey = ''
    remoteTargetsLoading = false
    selectedTargetKeys: Record<number, string> = {}

    private targetsAbort: AbortController | null = null
    private targetVersion = 0

    readonly upstreamTypeOptions = UPSTREAM_TYPE_OPTIONS
    readonly schemeOptions = UPSTREAM_SCHEME_OPTIONS
    readonly hashOnOptions = HASH_ON_OPTIONS

    get canLoadUpstreamTargets() {
        return this.portal.hasPerm('GET /api/docker/containers') ||
            this.portal.hasPerm('GET /api/swarm/services') ||
            this.portal.hasPerm('GET /api/node/nodes')
    }

    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.abortTargets()
        }
    }

    beforeUnmount() {
        this.abortTargets()
    }

    private abortTargets() {
        this.targetsAbort?.abort()
        this.targetsAbort = null
        this.remoteTargetsLoading = false
    }

    get selectedHashOnOption() {
        return this.hashOnOptions.find(item => item.value === this.formData.hash_on) || this.hashOnOptions[0]
    }

    get advancedSummary() {
        const f = this.formData
        return upstreamAdvancedSummary(f.scheme, f.pass_host, f.upstream_host, hasUpstreamTimeout(f)).join(' · ')
    }

    resetForm() {
        this.formData = defaultFormData()
    }

    async show(upstream: ApisixUpstream | null = null) {
        if (this.modalLoading || this.isOpen) {
            return
        }
        this.showAdvanced = false
        this.selectedTargetKeys = {}
        if (upstream) {
            const upstreamType = normalizeUpstreamType(upstream.type)
            this.isEditMode = true
            this.formData = {
                id: upstream.id || '',
                name: upstream.name || '',
                desc: upstream.desc || '',
                type: upstreamType,
                scheme: normalizeUpstreamScheme(upstream.scheme),
                pass_host: upstream.pass_host || 'pass',
                upstream_host: upstream.upstream_host || '',
                hash_on: upstream.hash_on || 'vars',
                key: upstream.key || (upstreamType === 'chash' ? 'remote_addr' : ''),
                nodes: normalizeUpstreamFormNodes(upstream),
                timeout_connect: upstream.timeout?.connect ?? '',
                timeout_send: upstream.timeout?.send ?? '',
                timeout_read: upstream.timeout?.read ?? ''
            }
        } else {
            this.isEditMode = false
            this.resetForm()
        }
        this.isOpen = true
        this.modalLoading = false
        this.loadTargets()
    }

    addNode() {
        this.formData.nodes.push(createNode())
    }

    removeNode(index: number) {
        if (this.formData.nodes.length <= 1) {
            return
        }
        this.formData.nodes.splice(index, 1)
        const nextKeys: Record<number, string> = {}
        for (const [k, v] of Object.entries(this.selectedTargetKeys)) {
            const idx = Number(k)
            if (idx < index) {
                nextKeys[idx] = v
            } else if (idx > index) {
                nextKeys[idx - 1] = v
            }
        }
        this.selectedTargetKeys = nextKeys
    }

    getPortOptions(index: number, host: string) {
        return findTargetPortsByHost(this.upstreamTargets, host, this.selectedTargetKeys[index])
    }

    selectTarget(index: number, target: UpstreamTarget) {
        const node = this.formData.nodes[index]
        if (!node) {
            return
        }
        this.selectedTargetKeys = { ...this.selectedTargetKeys, [index]: target.key }
        node.host = target.host
        node.port = target.defaultPort
    }

    updateNode(index: number, field: 'host' | 'port', value: string) {
        const node = this.formData.nodes[index]
        if (!node) {
            return
        }
        if (field === 'host') {
            const nextKeys = { ...this.selectedTargetKeys }
            delete nextKeys[index]
            this.selectedTargetKeys = nextKeys
        }
        node[field] = value
        if (field === 'host') {
            const port = defaultPortForHost(this.upstreamTargets, value)
            if (port || !value.trim()) {
                node.port = port
            }
        }
    }

    loadTargets() {
        this.upstreamTargets = []
        this.gatewayKey = ''
        this.abortTargets()
        if (!this.canLoadUpstreamTargets) {
            return
        }
        const version = ++this.targetVersion
        const controller = new AbortController()
        this.targetsAbort = controller
        void loadUpstreamTargets({
            signal: controller.signal,
            onUpdate: catalog => {
                if (version !== this.targetVersion || !this.isOpen || controller.signal.aborted) {
                    return
                }
                this.upstreamTargets = catalog.targets
                this.remoteTargetsLoading = catalog.remoteLoading
            },
        })
    }

    get checkedNodes() {
        // 更新会整体替换节点列表，不能静默过滤尚未填完的行。
        const nodes: ApisixUpstreamNode[] = []
        for (const [index, node] of this.formData.nodes.entries()) {
            const host = node.host.trim()
            const rawPort = String(node.port ?? '').trim()
            if (node.isNew && !host && !rawPort && node.weight === 1) {
                continue
            }
            if (!host) {
                return { error: this.$t('请填写第 {0} 行的上游主机', index + 1) }
            }
            const port = Number(rawPort)
            if (!/^\d+$/.test(rawPort) || port < 1 || port > 65535) {
                return { error: this.$t('第 {0} 行的端口必须是 1 到 65535 之间的整数', index + 1) }
            }
            nodes.push({
                host, port,
                weight: Number(node.weight) >= 0 ? Number(node.weight) : 1
            })
        }
        return { nodes }
    }

    buildPayload(nodes: ApisixUpstreamNode[]): ApisixUpstreamCreate | ApisixUpstreamUpdate {
        const payload: ApisixUpstreamCreate = {
            name: this.formData.name.trim(),
            desc: this.formData.desc.trim(),
            type: this.formData.type,
            scheme: this.formData.scheme,
            pass_host: this.formData.pass_host,
            nodes
        }

        if (this.formData.pass_host === 'rewrite') {
            payload.upstream_host = this.formData.upstream_host.trim()
        }

        const connect = Number(this.formData.timeout_connect) || 0
        const send = Number(this.formData.timeout_send) || 0
        const read = Number(this.formData.timeout_read) || 0
        if (connect > 0 || send > 0 || read > 0) {
            payload.timeout = { connect: connect || undefined, send: send || undefined, read: read || undefined }
        }

        if (this.formData.type === 'chash') {
            payload.hash_on = this.formData.hash_on
            if (this.formData.key.trim()) {
                payload.key = this.formData.key.trim()
            }
        }

        return payload
    }

    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        if (!this.formData.name.trim()) {
            this.portal.showNotification('error', this.$t('上游名称不能为空'))
            return
        }
        const message = upstreamHostError(this.formData.pass_host, this.formData.upstream_host)
        if (message) {
            this.showAdvanced = true
            this.$nextTick(() => this.upstreamHostRef?.focusHost())
            this.portal.showNotification('error', message)
            return
        }
        const { nodes } = this.checkedNodes
        if (!nodes) {
            return
        }
        if (nodes.length === 0) {
            this.portal.showNotification('error', this.$t('至少需要配置一个有效节点'))
            return
        }

        const payload = this.buildPayload(nodes)
        this.modalLoading = true
        try {
            if (this.isEditMode) {
                await api.apisixUpstreamUpdate(this.formData.id, payload)
            } else {
                await api.apisixUpstreamCreate(payload)
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(UpstreamEditModal)
</script>

<template>
  <BaseModal
    v-model="isOpen" :title="isEditMode ? $t('编辑上游') : $t('创建上游')" :loading="modalLoading"
    :confirm-disabled="!!checkedNodes.error" confirm-class="btn-emerald" @confirm="handleConfirm"
  >
    <div class="space-y-4">
      <div class="form-grid form-grid-md">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('名称') }} <span class="text-red-500">*</span></span>
            <input v-model="formData.name" type="text" class="input" :placeholder="$t('请输入上游名称')" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('负载均衡策略') }}</span>
            <select v-model="formData.type" class="input">
              <option v-for="item in upstreamTypeOptions" :key="item.value" :value="item.value">{{ $t(item.label) }} - {{ $t(item.desc) }}</option>
            </select>
          </label>
        </div>
      </div>

      <div>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <textarea v-model="formData.desc" rows="2" class="input"></textarea>
        </label>
        <p class="form-help">{{ $t('可选') }}</p>
      </div>


      <div v-if="formData.type === 'chash'" class="form-grid form-grid-md rounded-xl border border-emerald-100 bg-emerald-50/40 p-4">
        <div>
          <label class="block">
            <span class="form-label">Hash On</span>
            <select v-model="formData.hash_on" class="input bg-white">
              <option v-for="item in hashOnOptions" :key="item.value" :value="item.value">{{ $t(item.label) }}</option>
            </select>
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">Key</span>
            <input v-model="formData.key" type="text" class="input bg-white" :placeholder="$t(selectedHashOnOption.keyPlaceholder)" />
          </label>
          <p class="form-help">{{ $t(selectedHashOnOption.keyHint) }}</p>
        </div>
      </div>

      <div class="panel-frame">
        <div class="flex items-center justify-between bg-slate-50 px-4 py-3 border-b border-slate-200">
          <div>
            <h2 class="config-section-title">{{ $t('节点配置') }}</h2>
          </div>
          <button type="button" class="btn btn-secondary btn-sm" @click="addNode()">
            <i class="fas fa-plus"></i>{{ $t('添加节点') }}
          </button>
        </div>
        <div class="divide-y divide-slate-100">
          <div v-for="(node, index) in formData.nodes" :key="index" class="grid grid-cols-12 gap-2 p-3 items-start">
            <div class="col-span-12 md:col-span-5">
              <label class="form-label">Host</label>
              <UpstreamTargetSelect
                v-if="canLoadUpstreamTargets" v-model:gateway-key="gatewayKey" gateway="apisix"
                :model-value="node.host" :port="String(node.port || '')" :targets="upstreamTargets"
                :selected-key="selectedTargetKeys[index]" :remote-loading="remoteTargetsLoading"
                @update:model-value="updateNode(index, 'host', $event)" @select-target="selectTarget(index, $event)"
              />
              <input v-else v-model="node.host" type="text" class="input" :placeholder="$t('请输入 Host（IP 或域名）')" />
              <p class="form-help">{{ $t('例如：127.0.0.1 或 nginx') }}</p>
            </div>
            <div class="col-span-12 sm:col-span-5 md:col-span-3">
              <label class="form-label">Port</label>
              <ContainerPortSelect v-if="canLoadUpstreamTargets" :model-value="String(node.port || '')" :port-options="getPortOptions(index, node.host)" :placeholder="$t('请输入端口')" @update:model-value="updateNode(index, 'port', $event)" />
              <input v-else v-model="node.port" type="number" min="1" max="65535" class="input" :placeholder="$t('请输入端口')" />
              <p class="form-help">{{ $t('例如：8080') }}</p>
            </div>
            <div class="col-span-10 sm:col-span-5 md:col-span-3">
              <label class="block">
                <span class="form-label">{{ $t('权重') }}</span>
                <input v-model.number="node.weight" type="number" min="0" class="input" />
              </label>
            </div>
            <div class="col-span-2 md:col-span-1">
              <label class="form-label invisible" aria-hidden="true">·</label>
              <div class="form-control flex items-center justify-end">
                <button type="button" :disabled="formData.nodes.length <= 1" class="btn-icon btn-icon-red" :title="$t('删除节点')" @click="removeNode(index)">
                  <i class="fas fa-trash text-xs"></i>
                </button>
              </div>
            </div>
          </div>
        </div>
        <p class="form-help px-3 pb-3">{{ $t('填写后端服务地址和权重') }}</p>
      </div>
      <div>
        <button type="button" class="form-disclosure" :aria-expanded="showAdvanced" @click="showAdvanced = !showAdvanced">
          <i class="fas fa-sliders w-4 shrink-0 text-center" aria-hidden="true"></i>
          <span>{{ $t('高级选项') }}</span>
          <i class="fas fa-chevron-down" aria-hidden="true"></i>
        </button>
        <p v-if="!showAdvanced && advancedSummary" class="form-help break-all px-3">{{ advancedSummary }}</p>
        <div v-if="showAdvanced" class="mt-3 space-y-4">
          <div>
            <label class="block">
              <span class="form-label">{{ $t('回源协议') }}</span>
              <select v-model="formData.scheme" class="input">
                <option v-for="item in schemeOptions" :key="item.value" :value="item.value">{{ $t(item.label) }} - {{ $t(item.desc) }}</option>
              </select>
            </label>
          </div>
          <UpstreamHostFields ref="upstreamHostRef" v-model:pass-host="formData.pass_host" v-model:upstream-host="formData.upstream_host" />
          <TimeoutFields
            v-model:connect="formData.timeout_connect"
            v-model:send="formData.timeout_send"
            v-model:read="formData.timeout_read"
            hide-legend
          />
        </div>
      </div>
    </div>

    <template v-if="checkedNodes.error" #footer-note>
      <p class="text-amber-700" role="alert">{{ checkedNodes.error }}</p>
    </template>
    <template #confirm-text>
      {{ isEditMode ? $t('保存') : $t('新建') }}
    </template>
  </BaseModal>
</template>
