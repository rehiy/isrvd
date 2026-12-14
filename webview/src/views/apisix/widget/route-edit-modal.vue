<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type {
    ApisixPluginConfig,
    ApisixRoute,
    ApisixRouteUpstreamFormNode,
    ApisixRouteUpstreamMode,
    ApisixUpstream,
    ApisixUpstreamConfig,
    ApisixUpstreamScheme,
    ApisixUpstreamPassHost,
    DockerContainerInfo
} from '@/service/types'

import {
    buildRoutePayload,
    detectRouteUpstreamMode,
    formatRouteUpstreamSummary,
    isComplexInlineUpstream,
    normalizeUpstreamFormNodes,
    normalizeUpstreamScheme,
    preserveRouteUpstream,
    routeUpstreamSignature,
    upstreamAdvancedSummary,
    upstreamHostError
} from '@/helper/apisix'

import ContainerPortSelect from '@/component/docker/container-port-select.vue'
import ContainerSelect from '@/component/docker/container-select.vue'
import BaseModal from '@/component/modal.vue'
import ToggleCard from '@/component/toggle-card.vue'

import PluginConfigPanel from './plugin-config-panel.vue'
import UpstreamHostFields from './upstream-host-fields.vue'

interface ApisixRouteUpstreamModeCard {
    value: ApisixRouteUpstreamMode
    title: string
    desc: string
    icon: string
    tone: 'indigo' | 'emerald' | 'slate'
}

// ─── 模块级静态常量 ───

const UPSTREAM_MODE_CARDS: ApisixRouteUpstreamModeCard[] = [
    { value: 'nodes', title: '内联上游节点', desc: '为当前路由直接配置后端服务地址列表', icon: 'fa-server', tone: 'indigo' },
    { value: 'upstream_id', title: '引用已有上游', desc: '复用已创建的上游对象，便于统一管理', icon: 'fa-diagram-project', tone: 'emerald' },
    { value: 'none', title: '空上游', desc: '不配置后端转发，仅使用路由的匹配和插件', icon: 'fa-ban', tone: 'slate' }
]

const TONE_CARD_ACTIVE: Record<string, string> = {
    indigo: 'border-indigo-300 bg-indigo-50 text-indigo-700',
    emerald: 'border-emerald-300 bg-emerald-50 text-emerald-700',
    slate: 'border-slate-300 bg-slate-100 text-slate-700'
}
const TONE_ICON_ACTIVE: Record<string, string> = { indigo: 'bg-indigo-100', emerald: 'bg-emerald-100', slate: 'bg-slate-200' }

const defaultFormData = () => ({
    name: '',
    desc: '',
    uris: '',
    hosts: '',
    status: 1,
    priority: 0,
    enable_websocket: false,
    plugin_config_id: '',
    plugins: {} as Record<string, unknown>,
    upstream_mode: 'nodes' as ApisixRouteUpstreamMode,
    upstream_id: '',
    upstream_nodes: [{ host: '', port: '', weight: 1 }] as ApisixRouteUpstreamFormNode[],
    upstream_scheme: 'http' as ApisixUpstreamScheme,
    upstream_pass_host: 'pass' as ApisixUpstreamPassHost,
    upstream_host: '',
    timeout_connect: '' as string | number,
    timeout_send: '' as string | number,
    timeout_read: '' as string | number,
})

@Component({
    expose: ['show'],
    components: { BaseModal, ContainerPortSelect, ContainerSelect, PluginConfigPanel, ToggleCard, UpstreamHostFields },
    emits: ['success']
})
class RouteEditModal extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    isEditMode = false
    showAdvanced = false
    editingRouteId = ''
    originalUpstream: ApisixUpstreamConfig | null = null
    initialUpstream: string | undefined = undefined
    declare $refs: { pluginPanel: InstanceType<typeof PluginConfigPanel>; upstreamHost: InstanceType<typeof UpstreamHostFields> }

    pluginConfigs: ApisixPluginConfig[] = []
    upstreams: ApisixUpstream[] = []
    containers: DockerContainerInfo[] = []
    availablePlugins: Record<string, { schema: Record<string, unknown> }> = {}
    routes: ApisixRoute[] = []

    formData = defaultFormData()

    // 暴露常量给模板
    readonly upstreamModeCards = UPSTREAM_MODE_CARDS

    // ─── 计算属性 ───
    get canLoadDockerContainers() {
        return this.portal.hasPerm('GET /api/docker/containers')
    }

    get inlineUpstreamReadOnly() {
        return !!this.originalUpstream && isComplexInlineUpstream(this.originalUpstream)
    }

    get checkInlineUpstream() {
        const form = this.formData
        return form.upstream_mode === 'nodes' && !preserveRouteUpstream(form, this.originalUpstream, this.initialUpstream)
    }

    get upstreamSummary() {
        return formatRouteUpstreamSummary({ upstream: this.originalUpstream ?? undefined })
    }

    get routeValidationMessage() {
        const mode = this.formData.upstream_mode
        if (mode === 'upstream_id') {
            return this.formData.upstream_id.trim() ? '' : this.$t('请选择要引用的上游对象')
        }
        if (!this.checkInlineUpstream) {
            return ''
        }

        const node = this.formData.upstream_nodes[0] || this.createUpstreamNode()
        const hasHost = !!node.host.trim()
        const hasPort = !!String(node.port).trim()
        if (!hasHost && !hasPort) {
            return this.$t('请填写上游主机和端口')
        }
        if (hasHost !== hasPort) {
            return this.$t('上游主机和端口需要同时填写')
        }
        if (hasPort && !/^\d+$/.test(String(node.port).trim())) {
            return this.$t('上游端口必须为数字')
        }

        return ''
    }

    get advancedSummary() {
        const f = this.formData
        const items = f.upstream_mode === 'nodes' && !this.inlineUpstreamReadOnly
            ? upstreamAdvancedSummary(f.upstream_scheme, f.upstream_pass_host, f.upstream_host, [f.timeout_connect, f.timeout_send, f.timeout_read].some(v => Number(v) > 0))
            : []
        if (f.enable_websocket) {
            items.unshift(this.$t('WebSocket 代理'))
        }
        return items.join(' · ')
    }

    // ─── 模式卡片样式 ───
    modeCardClass(item: ApisixRouteUpstreamModeCard) {
        const active = this.formData.upstream_mode === item.value
        return `option-card ${active ? TONE_CARD_ACTIVE[item.tone] : 'option-card-inactive'}`
    }

    modeCardIconClass(item: ApisixRouteUpstreamModeCard) {
        const active = this.formData.upstream_mode === item.value
        return `option-card-icon ${active ? TONE_ICON_ACTIVE[item.tone] : 'bg-slate-100'}`
    }

    upstreamNodeSummary(upstream: ApisixUpstream) {
        const nodes = upstream.nodes
        if (Array.isArray(nodes)) {
            const labels = nodes.map(node => `${node.host || '-'}:${node.port || '-'}`)
            return labels.length > 2 ? this.$t('{0} 等 {1} 个节点', labels.slice(0, 2).join(', '), labels.length) : labels.join(', ')
        }
        if (nodes && typeof nodes === 'object') {
            const labels = Object.keys(nodes)
            return labels.length > 2 ? this.$t('{0} 等 {1} 个节点', labels.slice(0, 2).join(', '), labels.length) : labels.join(', ')
        }
        return this.$t('无节点')
    }

    upstreamOptionLabel(upstream: ApisixUpstream) {
        const name = upstream.name || upstream.id || this.$t('未命名上游')
        const type = upstream.type || 'roundrobin'
        const desc = upstream.desc ? this.$t('描述: {0}', upstream.desc) : ''
        return [name, this.$t('类型: {0}', type), this.$t('节点: {0}', this.upstreamNodeSummary(upstream)), desc].filter(Boolean).join(' ｜ ')
    }

    // ─── 方法 ───
    resetForm() {
        Object.assign(this.formData, defaultFormData())
        this.editingRouteId = ''
        this.originalUpstream = null
        this.initialUpstream = undefined
        this.showAdvanced = false
    }

    createUpstreamNode(): ApisixRouteUpstreamFormNode {
        return { host: '', port: '', weight: 1 }
    }

    // ─── 上游节点管理 ───
    setUpstreamMode(mode: ApisixRouteUpstreamMode) {
        this.formData.upstream_mode = mode
        if (mode === 'nodes') {
            this.formData.upstream_nodes = [this.formData.upstream_nodes[0] || this.createUpstreamNode()]
        }
    }

    getPortsByHost(host: string): string[] {
        return this.containers.find(c => c.name === host.trim())?.ports || []
    }

    updateUpstreamNode(index: number, field: 'host' | 'port', value: string) {
        const next = [...this.formData.upstream_nodes]
        const node = next[index]
        if (!node) {
            return
        }
        node[field] = value
        if (field === 'host' && value.trim()) {
            const port = (this.getPortsByHost(value)[0] || '').split('/')[0].split(':').pop() || ''
            if (port) {
                node.port = port
            }
        }
        this.formData.upstream_nodes = next
    }

    private resourceVersion = 0

    loadResources(allRoutes: ApisixRoute[]) {
        this.routes = this.portal.hasPerm('GET /api/apisix/routes') ? allRoutes : []
        this.pluginConfigs = []
        this.upstreams = []
        this.availablePlugins = {}
        this.containers = []

        const version = ++this.resourceVersion
        void Promise.allSettled([
            this.portal.hasPerm('GET /api/apisix/plugin-configs') ? api.apisixPluginConfigList() : undefined,
            this.portal.hasPerm('GET /api/apisix/upstreams') ? api.apisixUpstreamList() : undefined,
            this.portal.hasPerm('GET /api/apisix/plugins') ? api.apisixPluginList() : undefined,
            this.canLoadDockerContainers ? api.dockerContainerList() : undefined,
        ]).then(([configs, upstreams, plugins, containers]) => {
            if (version !== this.resourceVersion || !this.isOpen) {
                return
            }
            this.pluginConfigs = configs.status === 'fulfilled' ? configs.value?.payload ?? [] : []
            this.upstreams = upstreams.status === 'fulfilled' ? upstreams.value?.payload ?? [] : []
            this.availablePlugins = plugins.status === 'fulfilled' ? plugins.value?.payload ?? {} : {}
            this.containers = containers.status === 'fulfilled' ? (containers.value?.payload ?? []).filter(c => c.state === 'running') : []
        })
    }

    async show(route: ApisixRoute | null, allRoutes: ApisixRoute[]) {
        if (this.modalLoading || this.isOpen || (route && (!route.id || !this.portal.hasPerm('GET /api/apisix/route/:id')))) {
            return
        }
        this.resetForm()
        this.isEditMode = !!route
        this.modalLoading = true
        this.isOpen = true
        try {
            this.loadResources(allRoutes)
            if (route?.id) {
                this.editingRouteId = route.id
                const detail = await api.apisixRouteInspect(route.id).catch(() => null)
                if (!detail) {
                    this.isOpen = false
                    return
                }
                const r = detail.payload
                if (!r) {
                    this.portal.showNotification('error', this.$t('加载路由详情失败'))
                    this.isOpen = false
                    return
                }
                const plugins = r.plugins || {}
                const upstreamMode = detectRouteUpstreamMode(r)
                const upstream = upstreamMode === 'nodes' ? r.upstream : undefined
                this.originalUpstream = upstream ?? null
                Object.assign(this.formData, {
                    name: r.name || '',
                    desc: r.desc || '',
                    uris: (r.uris?.length ? r.uris : [r.uri || '']).filter(Boolean).join('\n'),
                    hosts: (r.hosts?.length ? r.hosts : [r.host || '']).filter(Boolean).join('\n'),
                    status: r.status ?? 0,
                    priority: r.priority ?? 0,
                    enable_websocket: r.enable_websocket || false,
                    plugin_config_id: r.plugin_config_id || '',
                    plugins,
                    upstream_mode: upstreamMode,
                    upstream_id: r.upstream_id || '',
                    upstream_nodes: normalizeUpstreamFormNodes(upstream).slice(0, 1),
                    upstream_scheme: normalizeUpstreamScheme(upstream?.scheme),
                    upstream_pass_host: upstream?.pass_host || 'pass',
                    upstream_host: upstream?.upstream_host || '',
                    timeout_connect: upstream?.timeout?.connect ?? '',
                    timeout_send: upstream?.timeout?.send ?? '',
                    timeout_read: upstream?.timeout?.read ?? '',
                })
                this.initialUpstream = upstream ? routeUpstreamSignature(this.formData) : undefined
            }
        } finally {
            this.modalLoading = false
        }
    }

    onPluginsUpdate(plugins: Record<string, unknown>) {
        this.formData.plugins = plugins
    }

    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        if (!this.formData.name.trim()) {
            return this.portal.showNotification('error', this.$t('路由名称不能为空'))
        }
        if (!this.formData.uris.split('\n').map(s => s.trim()).filter(Boolean).length) {
            return this.portal.showNotification('error', this.$t('URI 不能为空'))
        }
        if (this.$refs.pluginPanel?.pluginsJsonError) {
            return this.portal.showNotification('error', this.$t('请修正 Plugin JSON 格式错误'))
        }
        if (this.routeValidationMessage) {
            return this.portal.showNotification('error', this.routeValidationMessage)
        }

        if (this.checkInlineUpstream) {
            const message = upstreamHostError(this.formData.upstream_pass_host, this.formData.upstream_host)
            if (message) {
                this.showAdvanced = true
                this.$nextTick(() => this.$refs.upstreamHost?.focusHost())
                return this.portal.showNotification('error', message)
            }
        }

        this.modalLoading = true
        try {
            const payload = buildRoutePayload(this.formData, this.originalUpstream, this.initialUpstream)
            if (this.isEditMode) {
                await api.apisixRouteUpdate(this.editingRouteId, payload)
                this.portal.showNotification('success', this.$t('路由更新成功'))
            } else {
                await api.apisixRouteCreate(payload)
                this.portal.showNotification('success', this.$t('路由创建成功'))
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(RouteEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="isEditMode ? $t('编辑路由') : $t('新建路由')" :loading="modalLoading" confirm-class="btn-indigo" @confirm="handleConfirm">
    <div class="space-y-4">
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('名称') }} <span class="text-red-500">*</span></span>
            <input v-model="formData.name" type="text" class="input" :placeholder="$t('请输入路由名称')" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('优先级') }}</span>
            <input v-model.number="formData.priority" type="number" class="input" min="0" />
          </label>
          <p class="form-help">{{ $t('可选') }}</p>
        </div>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <textarea v-model="formData.desc" rows="2" class="input"></textarea>
        </label>
        <p class="form-help">{{ $t('可选') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('URI') }}<span class="text-red-500">*</span></span>
          <textarea v-model="formData.uris" rows="3" class="input font-mono text-sm" :placeholder="$t('请输入 URI（支持通配符）')"></textarea>
        </label>
        <p class="form-help">{{ $t('每行一个，例如：/api/v1/* 或 /api/v2/*') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('Host') }}</span>
          <textarea v-model="formData.hosts" rows="2" class="input font-mono text-sm"></textarea>
        </label>
        <p class="form-help">{{ $t('每行一个，留空匹配所有，例如：example.com 或 *.example.com') }}</p>
      </div>

      <div class="border border-slate-200 rounded-xl p-4">
        <div class="flex items-center justify-between mb-3">
          <div>
            <label class="form-label">{{ $t('上游配置') }}</label>
          </div>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-3 gap-3 mb-4">
          <button v-for="item in upstreamModeCards" :key="item.value" type="button" :class="modeCardClass(item)" @click="setUpstreamMode(item.value)">
            <div class="flex items-center gap-2 mb-1">
              <div :class="modeCardIconClass(item)"><i class="fas text-sm" :class="item.icon"></i></div>
              <span class="text-sm font-semibold">{{ $t(item.title) }}</span>
            </div>
            <div class="text-xs opacity-80 leading-5">{{ $t(item.desc) }}</div>
          </button>
        </div>
        <p v-if="!inlineUpstreamReadOnly" class="form-help mb-4">{{ $t('支持直接输入单个上游、引用已有上游或暂不配置上游') }}</p>

        <p v-if="formData.upstream_mode === 'nodes' && inlineUpstreamReadOnly" class="form-help">{{ $t('只读') }} · {{ upstreamSummary }}</p>
        <template v-else-if="formData.upstream_mode === 'nodes'">
          <div class="grid grid-cols-[2fr_1fr] gap-2 items-center">
            <ContainerSelect v-if="canLoadDockerContainers" :model-value="formData.upstream_nodes[0]?.host || ''" :containers="containers" :placeholder="$t('请输入 Host（IP 或容器名）')" @update:model-value="updateUpstreamNode(0, 'host', $event)" />
            <input v-else :value="formData.upstream_nodes[0]?.host || ''" type="text" class="input" :placeholder="$t('请输入 Host（IP 或域名）')" @input="updateUpstreamNode(0, 'host', ($event.target as HTMLInputElement).value)" />
            <ContainerPortSelect v-if="canLoadDockerContainers" :model-value="formData.upstream_nodes[0]?.port || ''" :ports="getPortsByHost(formData.upstream_nodes[0]?.host || '')" :placeholder="$t('请输入端口')" @update:model-value="updateUpstreamNode(0, 'port', $event)" />
            <input v-else :value="formData.upstream_nodes[0]?.port || ''" type="text" class="input" :placeholder="$t('请输入端口')" @input="updateUpstreamNode(0, 'port', ($event.target as HTMLInputElement).value)" />
          </div>
          <p class="form-help">{{ $t('例如：Host 填写 127.0.0.1 或 nginx，Port 填写 8080') }}；{{ $t('直接输入模式仅提交一个上游节点；如需多节点负载均衡，请先在「上游管理」中创建后再引用。') }}</p>
        </template>

        <template v-else-if="formData.upstream_mode === 'upstream_id'">
          <select v-model="formData.upstream_id" class="input">
            <option value="">{{ $t('请选择已有上游') }}</option>
            <option v-if="formData.upstream_id && !upstreams.some(upstream => upstream.id === formData.upstream_id)" :value="formData.upstream_id">{{ formData.upstream_id }}</option>
            <option v-for="upstream in upstreams" :key="upstream.id" :value="upstream.id">{{ upstreamOptionLabel(upstream) }}</option>
          </select>
          <p class="form-help">{{ $t('回源协议、Host 传递和超时由引用的上游对象管理。') }}</p>
        </template>
        <div v-else class="text-sm text-slate-500 leading-6">{{ $t('当前保存只会提交路由匹配规则、状态和插件配置，不会附带内联节点，也不会引用已有上游。') }}</div>
        <p v-if="routeValidationMessage" class="modal-warning mt-3">{{ routeValidationMessage }}</p>
      </div>
      <div class="border-t border-slate-200 pt-6">
        <button type="button" class="btn btn-ghost btn-sm" :aria-expanded="showAdvanced" @click="showAdvanced = !showAdvanced">
          <i :class="['fas fa-chevron-down text-xs transition-transform', showAdvanced ? 'rotate-180' : '']" aria-hidden="true"></i>
          {{ $t('高级选项') }}
        </button>
        <p v-if="!showAdvanced && advancedSummary" class="form-help break-all">{{ advancedSummary }}</p>
        <div v-if="showAdvanced" class="mt-4 space-y-4">
          <ToggleCard v-model="formData.enable_websocket" :label="$t('WebSocket 代理')" :desc="$t('启用后支持 WebSocket 协议升级（ws:// / wss://）')" />
          <template v-if="!inlineUpstreamReadOnly && formData.upstream_mode === 'nodes'">
            <ToggleCard :model-value="formData.upstream_scheme === 'https'" :label="$t('HTTPS 回源')" :desc="$t('启用后以 HTTPS 协议转发到该上游节点（默认 HTTP）')" @update:model-value="formData.upstream_scheme = $event ? 'https' : 'http'" />

            <UpstreamHostFields ref="upstreamHost" v-model:pass-host="formData.upstream_pass_host" v-model:upstream-host="formData.upstream_host" />

            <fieldset class="min-w-0">
              <legend class="form-label">{{ $t('超时时间（秒）') }}</legend>
              <div class="grid grid-cols-1 md:grid-cols-3 gap-2">
                <label class="block">
                  <span class="form-label">{{ $t('连接超时') }}</span>
                  <input v-model.number="formData.timeout_connect" type="number" min="0" class="input" />
                </label>
                <label class="block">
                  <span class="form-label">{{ $t('写入超时') }}</span>
                  <input v-model.number="formData.timeout_send" type="number" min="0" class="input" />
                </label>
                <label class="block">
                  <span class="form-label">{{ $t('读取超时') }}</span>
                  <input v-model.number="formData.timeout_read" type="number" min="0" class="input" />
                </label>
              </div>
              <p class="form-help">{{ $t('留空或 0 表示使用 APISIX 默认超时（单位：秒）。') }}</p>
            </fieldset>
          </template>
        </div>
      </div>
      <div class="border border-slate-200 rounded-xl p-4">
        <div class="mb-3">
          <label class="block">
            <span class="form-label">{{ $t('引用插件配置') }}</span>
            <select v-model="formData.plugin_config_id" class="input">
              <option value="">{{ $t('不使用') }}</option>
              <option v-if="formData.plugin_config_id && !pluginConfigs.some(config => config.id === formData.plugin_config_id)" :value="formData.plugin_config_id">{{ formData.plugin_config_id }}</option>
              <option v-for="pc in pluginConfigs" :key="pc.id" :value="pc.id">{{ pc.desc || pc.id }}</option>
            </select>
          </label>
          <p class="form-help">{{ $t('选择已有的插件配置对象，与独立插件配置合并生效') }}</p>
        </div>

        <div class="border-t border-slate-200 pt-6">
          <PluginConfigPanel ref="pluginPanel" :plugins="formData.plugins" :available-plugins="availablePlugins" :show-import="true" :routes="routes" @update:plugins="onPluginsUpdate" />
        </div>
      </div>
    </div>

    <template #confirm-text>
      {{ isEditMode ? $t('保存') : $t('新建') }}
    </template>
  </BaseModal>
</template>
