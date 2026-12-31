<script lang="ts">
import { Component, Prop, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixRoute } from '@/service/types'

import CodeEditor from '@/component/coder'

// 插件必填字段按类型填入的默认值
const TYPE_DEFAULTS: Record<string, string | number | boolean | unknown[] | Record<string, unknown>> = { string: '', integer: 0, number: 0, boolean: false, array: [], object: {} }

@Component({
    expose: ['pluginsJsonError'],
    components: { CodeEditor },
    emits: ['update:plugins']
})
class PluginConfigPanel extends Vue {
    portal = usePortal()

    // ─── Props ───
    @Prop({ type: Object, default: () => ({}) }) plugins!: Record<string, unknown>
    @Prop({ type: Object, default: () => ({}) }) availablePlugins!: Record<string, { schema: Record<string, unknown> }>
    @Prop({ type: Boolean, default: false }) showImport!: boolean
    @Prop({ type: Array, default: () => [] }) routes!: ApisixRoute[]

    // ─── 数据属性 ───
    showPluginPanel = false
    showImportPanel = false
    pluginSearchKeyword = ''
    pluginsJson = '{}'
    pluginsJsonError = ''

    // 从路由导入
    importRouteId = ''
    importRoutePlugins: Record<string, unknown> | null = null
    importLoading = false
    selectedImportPlugins: Set<string> = new Set()
    private importRequest = 0

    // ─── 计算属性 ───
    // 是否可从现有路由导入插件
    get canImport() {
        return this.showImport && this.routes.length > 0 && this.portal.hasPerm('GET /api/apisix/routes') && this.portal.hasPerm('GET /api/apisix/route/:id')
    }

    // 编辑器的操作说明
    get editorHelp() {
        if (this.canImport) {
            return this.$t('可直接编辑 JSON，也支持从现有路由导入')
        }
        return this.canAddPreset ? this.$t('可直接编辑 JSON，或从插件列表添加') : this.$t('可直接编辑 JSON')
    }

    // 是否可从插件列表添加
    get canAddPreset() {
        return Object.keys(this.availablePlugins).length > 0 && this.portal.hasPerm('GET /api/apisix/plugins')
    }

    // 已配置的插件名称
    get currentPluginNames() { return Object.keys(this.plugins || {}) }

    // 按搜索词过滤后的可用插件
    get filteredAvailablePlugins() {
        const kw = this.pluginSearchKeyword.toLowerCase()
        const all = Object.keys(this.availablePlugins)
        return kw ? all.filter(n => n.toLowerCase().includes(kw)) : all
    }

    // ─── 监听器 ───
    // ─── Watchers ───
    // 外部修改插件后更新 JSON，内容相同时保留用户的排版
    @Watch('plugins', { deep: true })
    onPluginsChanged() {
        try {
            if (JSON.stringify(JSON.parse(this.pluginsJson || '{}')) === JSON.stringify(this.plugins)) {
                return
            }
        } catch {}
        this.syncJsonFromPlugins()
    }

    // ─── 方法 ───
    // 用当前插件重写 JSON 文本
    syncJsonFromPlugins() {
        const next = JSON.stringify(this.plugins, null, 2)
        if (next !== this.pluginsJson) {
            this.pluginsJson = next
            this.pluginsJsonError = ''
        }
    }

    // 解析编辑中的 JSON，有效且内容变化时才同步到表单。
    syncPluginsFromJson() {
        try {
            const parsed = JSON.parse(this.pluginsJson || '{}')
            if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
                this.pluginsJsonError = this.$t('请修正 Plugin JSON 格式错误')
                return
            }
            this.pluginsJsonError = ''
            if (JSON.stringify(parsed) !== JSON.stringify(this.plugins)) {
                this.$emit('update:plugins', parsed)
            }
        } catch (e: unknown) {
            this.pluginsJsonError = this.$t('JSON 格式错误: ') + (e instanceof Error ? e.message : String(e))
        }
    }

    // 移除插件
    removePlugin(name: string) {
        const p = { ...this.plugins }
        delete p[name]
        this.$emit('update:plugins', p)
    }

    // 按 schema 生成插件初始配置，只包含必填项和有默认值的字段。
    buildPluginDefault(schema: { properties?: Record<string, { type: string; default?: unknown }>; required?: string[] }) {
        if (!schema?.properties) {
            return {}
        }
        const required = new Set(schema.required || [])
        const result: Record<string, unknown> = {}
        for (const [key, def] of Object.entries(schema.properties)) {
            if (key === 'disable') {
                continue
            }
            if (required.has(key) || def.default !== undefined) {
                result[key] = def.default !== undefined ? def.default : (TYPE_DEFAULTS[def.type] ?? null)
            }
        }
        return result
    }

    // 添加插件并填入默认配置
    addPresetPlugin(name: string) {
        if (this.plugins[name] !== undefined) {
            return this.portal.showNotification('warning', this.$t('插件 {0} 已存在', name))
        }
        const p = { ...this.plugins, [name]: this.buildPluginDefault(this.availablePlugins[name]?.schema) }
        this.$emit('update:plugins', p)
        this.showPluginPanel = false
        this.pluginSearchKeyword = ''
    }

    // 处理 JSON 编辑
    onPluginsJsonInput(value: string) {
        this.pluginsJson = value
        this.syncPluginsFromJson()
    }

    // ─── 从路由导入 ───
    // 打开插件列表
    openPluginPanel() {
        this.showPluginPanel = true
        this.showImportPanel = false
    }

    // 打开路由导入面板
    openImportPanel() {
        this.showImportPanel = true
        this.showPluginPanel = false
    }

    // 加载所选路由的插件并默认全选。
    async onImportRouteChange() {
        const request = ++this.importRequest
        this.importRoutePlugins = null
        this.selectedImportPlugins = new Set()
        if (!this.importRouteId || !this.canImport) {
            this.importLoading = false
            return
        }
        this.importLoading = true
        try {
            const { payload } = await api.apisixRouteInspect(this.importRouteId)
            if (payload && request === this.importRequest && this.canImport) {
                this.importRoutePlugins = payload.plugins ?? {}
                this.selectedImportPlugins = new Set(Object.keys(this.importRoutePlugins))
            }
        } finally {
            if (request === this.importRequest) {
                this.importLoading = false
            }
        }
    }

    // 切换待导入的插件
    toggleImportPlugin(name: string) {
        const s = new Set(this.selectedImportPlugins)
        s.has(name) ? s.delete(name) : s.add(name)
        this.selectedImportPlugins = s
    }

    // 导入勾选的插件，同名插件以导入内容为准。
    importPluginsFromRoute() {
        if (!this.importRouteId) {
            return this.portal.showNotification('warning', this.$t('请先选择要导入的路由'))
        }
        const source = this.importRoutePlugins
        if (!source || !this.selectedImportPlugins.size) {
            return this.portal.showNotification('warning', this.$t('请至少勾选一个插件'))
        }
        const toImport = Object.fromEntries(
            [...this.selectedImportPlugins]
                .filter(n => source[n] !== undefined)
                .map(n => [n, source[n]])
        )
        const merged = { ...this.plugins, ...toImport }
        this.$emit('update:plugins', merged)
        this.showImportPanel = false
        this.importRouteId = ''
        this.importRoutePlugins = null
        this.selectedImportPlugins = new Set()
        this.portal.showNotification('success', this.$t('已导入 {0} 个插件', Object.keys(toImport).length))
    }

    // ─── 生命周期 ───
    created() {
        this.syncJsonFromPlugins()
    }
}

export default toNative(PluginConfigPanel)
</script>

<template>
  <div>
    <!-- 标题行 -->
    <div class="flex items-center justify-between">
      <div>
        <label class="form-label">{{ $t('插件配置') }}</label>
      </div>
      <div class="flex items-center gap-2">
        <button v-if="canAddPreset" type="button" class="btn-panel-toggle" :class="showPluginPanel ? 'btn-panel-toggle-active' : 'btn-panel-toggle-inactive'" @click="openPluginPanel"><i class="fas fa-puzzle-piece mr-1"></i>{{ $t('添加插件') }}</button>
        <button v-if="canImport" type="button" class="btn-panel-toggle" :class="showImportPanel ? 'btn-panel-toggle-active' : 'btn-panel-toggle-inactive'" @click="openImportPanel"><i class="fas fa-file-import mr-1"></i>{{ $t('从路由导入') }}</button>
      </div>
    </div>

    <!-- 插件选择面板 -->
    <div v-if="canAddPreset && showPluginPanel" class="rounded-lg border border-slate-200 overflow-hidden mt-3">
      <div class="px-3 py-2 bg-slate-50 border-b border-slate-100">
        <div class="relative">
          <i class="fas fa-search absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400 text-xs pointer-events-none"></i>
          <input v-model="pluginSearchKeyword" type="text" :placeholder="$t('请输入插件名称...')" class="w-full pl-7 pr-3 py-1.5 text-xs bg-white border border-slate-200 rounded-md focus:outline-none focus:ring-1 focus:ring-indigo-400 focus:border-indigo-300" />
        </div>
      </div>
      <div class="max-h-44 overflow-y-auto p-2 grid grid-cols-2 md:grid-cols-3 gap-1">
        <button
          v-for="name in filteredAvailablePlugins"
          :key="name"
          :disabled="plugins[name] !== undefined"
          :class="['px-2.5 py-1.5 text-xs rounded-lg text-left truncate transition-colors border', plugins[name] !== undefined ? 'bg-indigo-50 text-indigo-500 border-indigo-100 cursor-default' : 'bg-white hover:bg-slate-50 text-slate-700 border-slate-200 hover:border-slate-300']"
          @click="addPresetPlugin(name)"
        >
          <i v-if="plugins[name] !== undefined" class="fas fa-check text-[9px] mr-1"></i>{{ name }}
        </button>
      </div>
    </div>

    <!-- 从路由导入面板 -->
    <div v-if="canImport && showImportPanel" class="rounded-lg border border-slate-200 overflow-hidden mt-3">
      <div class="px-3 py-2 bg-slate-50 border-b border-slate-100">
        <select v-model="importRouteId" class="w-full text-xs bg-white border border-slate-200 rounded-md px-2.5 py-1.5 focus:outline-none focus:ring-1 focus:ring-indigo-400 focus:border-indigo-300" :aria-label="$t('选择来源路由...')" @change="onImportRouteChange">
          <option value="">{{ $t('选择来源路由...') }}</option>
          <option v-for="r in routes" :key="r.id" :value="r.id">{{ r.name || r.id }}</option>
        </select>
      </div>
      <div v-if="importLoading" class="py-5 text-center text-xs text-slate-400"><i class="fas fa-spinner fa-spin mr-1"></i>{{ $t('加载中...') }}</div>
      <div v-else-if="importRoutePlugins && Object.keys(importRoutePlugins).length > 0" class="p-2 space-y-2">
        <div class="max-h-32 overflow-y-auto space-y-0.5">
          <label v-for="(_, name) in importRoutePlugins" :key="name" class="check-label w-full rounded-lg px-2.5 py-1.5 hover:bg-slate-50 transition-colors">
            <input type="checkbox" :checked="selectedImportPlugins.has(name)" class="rounded border-slate-300 text-indigo-500 focus:ring-indigo-500" @change="toggleImportPlugin(name)" />
            <span class="text-xs text-slate-700 wrap-anywhere">{{ name }}</span>
          </label>
        </div>
        <button type="button" class="btn btn-indigo btn-sm w-full" @click="importPluginsFromRoute">{{ $t('导入选中') }} {{ selectedImportPlugins.size }} {{ $t('个插件') }}</button>
      </div>
      <div v-else-if="importRouteId" class="py-5 text-center text-xs text-slate-400">{{ importRoutePlugins ? $t('该路由没有插件配置') : $t('加载失败') }}</div>
    </div>

    <!-- 已添加插件 tags -->
    <div v-if="currentPluginNames.length > 0" class="flex flex-wrap gap-1 mt-3">
      <span v-for="name in currentPluginNames" :key="name" class="badge-sm gap-1 bg-indigo-50 text-indigo-700">{{ name }}<button type="button" class="btn-tag-remove" :aria-label="`${$t('删除')} ${name}`" @click="removePlugin(name)"><i class="fas fa-xmark text-[10px]"></i></button></span>
    </div>

    <!-- JSON 编辑器 -->
    <CodeEditor :model-value="pluginsJson" language="json" :label="$t('插件配置')" class="mt-3" :class="pluginsJsonError ? 'border-red-300 bg-red-50' : ''" :placeholder="$t('请输入插件配置 JSON...')" @update:model-value="onPluginsJsonInput" />
    <p class="form-help">{{ editorHelp }}；{{ $t('示例：') }}<code v-text="'{&quot;key-auth&quot;: {&quot;key&quot;: &quot;your-api-key&quot;}}'"></code></p>
    <p v-if="pluginsJsonError" class="text-xs text-red-500 mt-1">{{ pluginsJsonError }}</p>
  </div>
</template>
