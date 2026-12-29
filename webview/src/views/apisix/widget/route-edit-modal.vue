<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, Watch, toNative } from 'vue-facing-decorator'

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
    ApisixUpstreamPassHost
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
    hasUpstreamTimeout,
    upstreamAdvancedSummary,
    upstreamHostError
} from '@/helper/apisix'
import { isValidPort } from '@/helper/format'
import { defaultPortForHost, findTargetPortsByHost, loadUpstreamTargets } from '@/helper/upstream-targets'
import type { UpstreamTarget } from '@/helper/upstream-targets'

import ContainerPortSelect from '@/component/docker/container-port-select.vue'
import BaseModal from '@/component/modal.vue'
import ToggleCard from '@/component/toggle-card.vue'
import UpstreamTargetSelect from '@/component/upstream/upstream-target-select.vue'

import PluginConfigPanel from './plugin-config-panel.vue'
import TimeoutFields from './timeout-fields.vue'
import UpstreamHostFields from './upstream-host-fields.vue'

// ─── 模块级静态常量 ───

const UPSTREAM_MODES: { value: ApisixRouteUpstreamMode; title: string; desc: string; icon: string; activeClass: string; activeIconClass: string }[] = [
    { value: 'nodes', title: '内联上游节点', desc: '请填写上游主机和端口', icon: 'fa-server', activeClass: 'border-indigo-300 bg-indigo-50 text-indigo-700', activeIconClass: 'bg-indigo-100' },
    { value: 'upstream_id', title: '引用已有上游', desc: '复用已创建的上游对象，便于统一管理', icon: 'fa-diagram-project', activeClass: 'border-emerald-300 bg-emerald-50 text-emerald-700', activeIconClass: 'bg-emerald-100' },
    { value: 'none', title: '空上游', desc: '不转发到后端', icon: 'fa-ban', activeClass: 'border-slate-300 bg-slate-50 text-slate-700', activeIconClass: 'bg-slate-200' }
]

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
    components: { BaseModal, ContainerPortSelect, PluginConfigPanel, TimeoutFields, ToggleCard, UpstreamHostFields, UpstreamTargetSelect },
    emits: ['success']
})
class RouteEditModal extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    showAdvanced = false
    showPlugins = false
    @Setup(useId) readonly sectionId!: string
    editingRouteId = ''
    originalRouteTimeout: ApisixRoute['timeout'] = undefined
    routeTimeoutDraft = { connect: '' as string | number, send: '' as string | number, read: '' as string | number }
    originalUpstream: ApisixUpstreamConfig | null = null
    initialUpstream: string | undefined = undefined
    declare $refs: { pluginPanel: InstanceType<typeof PluginConfigPanel>; upstreamHost: InstanceType<typeof UpstreamHostFields> }

    pluginConfigs: ApisixPluginConfig[] = []
    upstreams: ApisixUpstream[] = []
    upstreamTargets: UpstreamTarget[] = []
    gatewayKey = ''
    remoteTargetsLoading = false
    selectedTargetKey = ''
    availablePlugins: Record<string, { schema: Record<string, unknown> }> = {}
    routes: ApisixRoute[] = []

    private targetsAbort: AbortController | null = null

    formData = defaultFormData()

    // 暴露常量给模板
    readonly upstreamModes = UPSTREAM_MODES

    // ─── 计算属性 ───
    get isEditMode() {
        return !!this.editingRouteId
    }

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

    get inlineUpstreamReadOnly() {
        return !!this.originalUpstream && isComplexInlineUpstream(this.originalUpstream)
    }

    get canEditInlineUpstream() {
        return this.formData.upstream_mode === 'nodes' && !this.inlineUpstreamReadOnly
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
        const hasPort = !!node.port.trim()
        if (!hasHost && !hasPort) {
            return this.$t('请填写上游主机和端口')
        }
        if (hasHost !== hasPort) {
            return this.$t('上游主机和端口需要同时填写')
        }
        if (!isValidPort(node.port)) {
            return this.$t('上游端口必须是 1 到 65535 之间的整数')
        }

        return ''
    }

    get advancedSummary() {
        const f = this.formData
        const items = this.canEditInlineUpstream
            ? upstreamAdvancedSummary(f.upstream_scheme, f.upstream_pass_host, f.upstream_host, !this.originalRouteTimeout && hasUpstreamTimeout(f))
            : []
        if (this.originalRouteTimeout) {
            items.push(this.$t('路由级超时（秒）'))
        }
        if (f.enable_websocket) {
            items.unshift(this.$t('WebSocket 代理'))
        }
        if (f.priority) {
            items.unshift(`${this.$t('优先级')}: ${f.priority}`)
        }
        return items.join(' · ')
    }

    get pluginSummary() {
        const { plugin_config_id: id, plugins } = this.formData
        const reference = this.pluginConfigs.find(config => config.id === id)
        return [id && (reference?.desc || id), ...Object.keys(plugins)].filter(Boolean).join(' · ') || this.$t('未配置')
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
    resetForm(routeId: string) {
        Object.assign(this.formData, defaultFormData())
        this.editingRouteId = routeId
        this.originalRouteTimeout = undefined
        this.originalUpstream = null
        this.initialUpstream = undefined
        this.showAdvanced = false
        this.showPlugins = false
        this.selectedTargetKey = ''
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

    getPortOptions(host: string) {
        return findTargetPortsByHost(this.upstreamTargets, host, this.selectedTargetKey)
    }

    selectUpstreamTarget(index: number, target: UpstreamTarget) {
        const next = [...this.formData.upstream_nodes]
        const node = next[index]
        if (!node) {
            return
        }
        this.selectedTargetKey = target.key
        node.host = target.host
        node.port = target.defaultPort
        this.formData.upstream_nodes = next
    }

    updateUpstreamNode(index: number, field: 'host' | 'port', value: string) {
        const next = [...this.formData.upstream_nodes]
        const node = next[index]
        if (!node) {
            return
        }
        if (field === 'host') {
            this.selectedTargetKey = ''
        }
        node[field] = value
        if (field === 'host') {
            const port = defaultPortForHost(this.upstreamTargets, value)
            if (port || !value.trim()) {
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
        this.upstreamTargets = []
        this.gatewayKey = ''
        this.abortTargets()

        const version = ++this.resourceVersion
        if (this.canLoadUpstreamTargets) {
            const controller = new AbortController()
            this.targetsAbort = controller
            void loadUpstreamTargets({
                signal: controller.signal,
                onUpdate: catalog => {
                    if (version !== this.resourceVersion || !this.isOpen || controller.signal.aborted) {
                        return
                    }
                    this.upstreamTargets = catalog.targets
                    this.remoteTargetsLoading = catalog.remoteLoading
                },
            })
        }

        void Promise.allSettled([
            this.portal.hasPerm('GET /api/apisix/plugin-configs') ? api.apisixPluginConfigList() : undefined,
            this.portal.hasPerm('GET /api/apisix/upstreams') ? api.apisixUpstreamList() : undefined,
            this.portal.hasPerm('GET /api/apisix/plugins') ? api.apisixPluginList() : undefined,
        ]).then(([configs, upstreams, plugins]) => {
            if (version !== this.resourceVersion || !this.isOpen) {
                return
            }
            this.pluginConfigs = configs.status === 'fulfilled' ? configs.value?.payload ?? [] : []
            this.upstreams = upstreams.status === 'fulfilled' ? upstreams.value?.payload ?? [] : []
            this.availablePlugins = plugins.status === 'fulfilled' ? plugins.value?.payload ?? {} : {}
        })
    }

    async show(route: ApisixRoute | null, allRoutes: ApisixRoute[]) {
        if (this.modalLoading || this.isOpen || (route && (!route.id || !this.portal.hasPerm('GET /api/apisix/route/:id')))) {
            return
        }
        this.resetForm(route?.id ?? '')
        this.modalLoading = true
        this.isOpen = true
        try {
            this.loadResources(allRoutes)
            if (this.editingRouteId) {
                const detail = await api.apisixRouteInspect(this.editingRouteId).catch(() => null)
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
                this.originalRouteTimeout = r.timeout
                this.routeTimeoutDraft = {
                    connect: r.timeout?.connect ?? '',
                    send: r.timeout?.send ?? '',
                    read: r.timeout?.read ?? '',
                }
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
            this.showPlugins = true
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

        let routeTimeout = this.originalRouteTimeout
        if (routeTimeout) {
            const { connect, send, read } = this.routeTimeoutDraft
            const changed = connect !== (routeTimeout.connect ?? '') || send !== (routeTimeout.send ?? '') || read !== (routeTimeout.read ?? '')
            if (changed) {
                const values = { connect: Number(connect), send: Number(send), read: Number(read) }
                if (connect === '' && send === '' && read === '') {
                    routeTimeout = undefined
                } else if (Object.values(values).every(value => Number.isSafeInteger(value) && value > 0)) {
                    routeTimeout = values
                } else {
                    this.showAdvanced = true
                    return this.portal.showNotification('error', this.$t('请将三个路由级超时都填为正整数，或全部留空。'))
                }
            }
        }

        this.modalLoading = true
        try {
            const payload = buildRoutePayload(this.formData, this.originalUpstream, this.initialUpstream)
            if (this.isEditMode) {
                if (routeTimeout) {
                    payload.timeout = routeTimeout
                }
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
    <div class="space-y-6">
      <div class="space-y-4">
        <label class="block">
          <span class="form-label">{{ $t('名称') }} <span class="text-red-500" aria-hidden="true">*</span></span>
          <input v-model="formData.name" type="text" class="input" aria-required="true" :placeholder="$t('请输入路由名称')" />
        </label>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <textarea v-model="formData.desc" rows="2" class="input block"></textarea>
        </label>
      </div>

      <section :aria-labelledby="`${sectionId}-match`">
        <h2 :id="`${sectionId}-match`" class="section-title">{{ $t('匹配条件') }}</h2>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class="min-w-0">
            <label class="block">
              <span class="form-label">{{ $t('URI') }} <span class="text-red-500" aria-hidden="true">*</span></span>
              <textarea v-model="formData.uris" rows="2" class="input block font-mono text-sm" aria-required="true" :placeholder="$t('请输入 URI（支持通配符）')"></textarea>
            </label>
            <p class="form-help">{{ $t('每行一个，例如：/api/v1/* 或 /api/v2/*') }}</p>
          </div>
          <div class="min-w-0">
            <label class="block">
              <span class="form-label">{{ $t('Host') }}</span>
              <textarea v-model="formData.hosts" rows="2" class="input block font-mono text-sm"></textarea>
            </label>
            <p class="form-help">{{ $t('每行一个，留空匹配所有，例如：example.com 或 *.example.com') }}</p>
          </div>
        </div>
      </section>

      <section :aria-labelledby="`${sectionId}-upstream`">
        <h2 :id="`${sectionId}-upstream`" class="section-title">{{ $t('上游配置') }}</h2>
        <div class="space-y-4">
          <div class="grid grid-cols-2 md:grid-cols-3 gap-3" role="group" :aria-labelledby="`${sectionId}-upstream`">
            <button
              v-for="item in upstreamModes" :key="item.value" type="button"
              class="option-card flex min-w-0 flex-col"
              :class="formData.upstream_mode === item.value ? item.activeClass : 'option-card-inactive'"
              :aria-label="$t(item.title)" :aria-describedby="`${sectionId}-upstream-${item.value}`"
              :aria-pressed="formData.upstream_mode === item.value" @click="setUpstreamMode(item.value)"
            >
              <div class="flex items-center gap-2 mb-1.5">
                <span class="option-card-icon shrink-0" :class="formData.upstream_mode === item.value ? item.activeIconClass : 'bg-slate-100'" aria-hidden="true"><i class="fas text-sm" :class="item.icon"></i></span>
                <span class="min-w-0 wrap-anywhere text-sm font-semibold leading-tight">{{ $t(item.title) }}</span>
              </div>
              <span :id="`${sectionId}-upstream-${item.value}`" class="wrap-anywhere text-xs opacity-75 leading-4">{{ $t(item.desc) }}</span>
            </button>
          </div>

          <p v-if="formData.upstream_mode === 'nodes' && inlineUpstreamReadOnly" class="detail-value-mono">{{ $t('只读') }} · {{ upstreamSummary }}</p>
          <div v-else-if="formData.upstream_mode === 'nodes'">
            <div class="form-grid gap-3 sm:grid-cols-[minmax(0,2fr)_minmax(9rem,1fr)]">
              <div class="min-w-0">
                <label :for="canLoadUpstreamTargets ? undefined : `${sectionId}-host`" class="form-label">{{ $t('主机') }}</label>
                <UpstreamTargetSelect
                  v-if="canLoadUpstreamTargets" v-model:gateway-key="gatewayKey" gateway="apisix"
                  :model-value="formData.upstream_nodes[0]?.host || ''" :port="formData.upstream_nodes[0]?.port || ''" :targets="upstreamTargets"
                  :selected-key="selectedTargetKey" :remote-loading="remoteTargetsLoading" :aria-label="$t('主机')"
                  @update:model-value="updateUpstreamNode(0, 'host', $event)" @select-target="selectUpstreamTarget(0, $event)"
                />
                <input v-else :id="`${sectionId}-host`" :value="formData.upstream_nodes[0]?.host || ''" type="text" class="input" :placeholder="$t('请输入 Host（IP 或域名）')" @input="updateUpstreamNode(0, 'host', ($event.target as HTMLInputElement).value)" />
              </div>
              <label class="block min-w-0">
                <span class="form-label">{{ $t('端口') }}</span>
                <ContainerPortSelect v-if="canLoadUpstreamTargets" :model-value="formData.upstream_nodes[0]?.port || ''" :port-options="getPortOptions(formData.upstream_nodes[0]?.host || '')" :placeholder="$t('请输入端口')" @update:model-value="updateUpstreamNode(0, 'port', $event)" />
                <input v-else :value="formData.upstream_nodes[0]?.port || ''" type="text" inputmode="numeric" class="input" :placeholder="$t('请输入端口')" @input="updateUpstreamNode(0, 'port', ($event.target as HTMLInputElement).value)" />
              </label>
            </div>
            <p class="form-help">{{ $t('例如：Host 填写 127.0.0.1 或 nginx，Port 填写 8080') }}；{{ $t('直接输入模式仅提交一个上游节点；如需多节点负载均衡，请先在「上游管理」中创建后再引用') }}</p>
          </div>
          <div v-else-if="formData.upstream_mode === 'upstream_id'">
            <select v-model="formData.upstream_id" class="input" :aria-label="$t('引用已有上游')">
              <option value="">{{ $t('请选择已有上游') }}</option>
              <option v-if="formData.upstream_id && !upstreams.some(upstream => upstream.id === formData.upstream_id)" :value="formData.upstream_id">{{ formData.upstream_id }}</option>
              <option v-for="upstream in upstreams" :key="upstream.id" :value="upstream.id">{{ upstreamOptionLabel(upstream) }}</option>
            </select>
            <p class="form-help">{{ originalRouteTimeout ? $t('回源协议和 Host 传递由引用的上游对象管理') : $t('回源协议、Host 传递和超时由引用的上游对象管理') }}</p>
          </div>
        </div>
      </section>
      <div class="space-y-3">
        <div>
          <h2>
            <button type="button" class="form-disclosure" :aria-controls="`${sectionId}-plugins`" :aria-expanded="showPlugins" @click="showPlugins = !showPlugins">
              <i class="fas fa-puzzle-piece w-4 shrink-0 text-center" aria-hidden="true"></i>
              <span class="min-w-0 shrink-0">{{ $t('插件配置') }}</span>
              <span v-if="!showPlugins" class="min-w-0 flex-1 truncate text-right text-xs font-normal text-slate-500" :title="pluginSummary">{{ pluginSummary }}</span>
              <i class="fas fa-chevron-down shrink-0" aria-hidden="true"></i>
            </button>
          </h2>
          <div v-show="showPlugins" :id="`${sectionId}-plugins`" class="mt-4 space-y-4">
            <div>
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
            <PluginConfigPanel ref="pluginPanel" :plugins="formData.plugins" :available-plugins="availablePlugins" :show-import="true" :routes="routes" @update:plugins="onPluginsUpdate" />
          </div>
        </div>

        <div>
          <h2>
            <button type="button" class="form-disclosure" :aria-controls="`${sectionId}-advanced`" :aria-expanded="showAdvanced" @click="showAdvanced = !showAdvanced">
              <i class="fas fa-sliders w-4 shrink-0 text-center" aria-hidden="true"></i>
              <span class="min-w-0 shrink-0">{{ $t('高级选项') }}</span>
              <span v-if="!showAdvanced && advancedSummary" class="min-w-0 flex-1 truncate text-right text-xs font-normal text-slate-500" :title="advancedSummary">{{ advancedSummary }}</span>
              <i class="fas fa-chevron-down shrink-0" aria-hidden="true"></i>
            </button>
          </h2>
          <div v-show="showAdvanced" :id="`${sectionId}-advanced`" class="mt-4 space-y-4">
            <div>
              <label class="block">
                <span class="form-label">{{ $t('优先级') }}</span>
                <input v-model.number="formData.priority" type="number" class="input" min="0" :aria-describedby="`${sectionId}-priority-help`" />
              </label>
              <p :id="`${sectionId}-priority-help`" class="form-help">{{ $t('多个路由同时匹配时，数值越大越优先，默认为 0') }}</p>
            </div>
            <UpstreamHostFields v-if="canEditInlineUpstream" ref="upstreamHost" v-model:pass-host="formData.upstream_pass_host" v-model:upstream-host="formData.upstream_host" split-on-rewrite />
            <TimeoutFields v-if="originalRouteTimeout" v-model:connect="routeTimeoutDraft.connect" v-model:send="routeTimeoutDraft.send" v-model:read="routeTimeoutDraft.read" route-override />
            <TimeoutFields v-else-if="canEditInlineUpstream" v-model:connect="formData.timeout_connect" v-model:send="formData.timeout_send" v-model:read="formData.timeout_read" hide-legend />
            <ToggleCard v-model="formData.enable_websocket" :label="$t('WebSocket 代理')" :desc="$t('启用后支持 WebSocket 协议升级（ws:// / wss://）')" />
            <ToggleCard v-if="canEditInlineUpstream" :model-value="formData.upstream_scheme === 'https'" :label="$t('HTTPS 回源')" :desc="$t('启用后以 HTTPS 协议转发到该上游节点（默认 HTTP）')" @update:model-value="formData.upstream_scheme = $event ? 'https' : 'http'" />
          </div>
        </div>
      </div>
    </div>

    <template v-if="routeValidationMessage" #footer-note>
      <p class="text-amber-700">{{ routeValidationMessage }}</p>
    </template>
    <template #confirm-text>
      {{ isEditMode ? $t('保存') : $t('新建') }}
    </template>
  </BaseModal>
</template>
