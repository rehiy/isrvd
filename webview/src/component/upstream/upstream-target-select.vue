<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { stringColor } from '@/helper/format'
import { compareGatewayNetworks, gatewayNameConflicts, suggestGatewayContainer } from '@/helper/upstream-targets'
import type { UpstreamGateway, UpstreamTarget, UpstreamTargetFilter, UpstreamTargetKind } from '@/helper/upstream-targets'

import Combobox from '@/component/combobox.vue'

interface TargetGroup {
    key: string
    label: string
    icon: string
    items: UpstreamTarget[]
}

interface NetworkHint {
    warning: boolean
    text: string
}

interface TargetTab {
    value: UpstreamTargetFilter
    label: string
    count: number
    nodeId?: string
}

// 目标所属的来源筛选项
function targetSource(target: UpstreamTarget): UpstreamTargetFilter {
    switch (target.kind) {
        case 'local_container':
            return 'local'
        case 'swarm_service':
            return 'swarm'
        case 'portmap':
            return 'portmap'
        default:
            return `remote:${target.nodeId}`
    }
}

@Component({
    components: { Combobox },
    emits: ['update:modelValue', 'update:gatewayKey', 'select-target']
})
class UpstreamTargetSelect extends Vue {
    @Prop({ type: String, default: '' }) readonly modelValue!: string
    @Prop({ type: String, default: '' }) readonly port!: string
    @Prop({ type: String, default: '' }) readonly selectedKey!: string
    @Prop({ type: Array, default: () => [] }) readonly targets!: UpstreamTarget[]
    @Prop({ type: String }) readonly gateway?: UpstreamGateway
    @Prop({ type: String, default: '' }) readonly gatewayKey!: string
    @Prop({ type: Boolean, default: false }) readonly remoteLoading!: boolean
    @Prop({ type: String, default: '请输入 Host（IP、容器名或服务名）' }) readonly placeholder!: string
    @Prop({ type: String, default: '' }) readonly ariaLabel!: string
    @Prop({ type: Boolean, default: false }) readonly disabled!: boolean

    activeFilter: UpstreamTargetFilter = 'all'
    activeNetwork = ''
    showUnreachable = false
    groupColor = stringColor

    // 本机容器目标
    get localContainers() {
        return this.targets.filter(target => target.kind === 'local_container')
    }

    // 是否需要按网络判断网关能否访问目标
    get compareNetworks() {
        return !!this.gateway && this.sourceTargets.some(target => target.kind !== 'portmap')
    }

    // 是否显示网关容器选择
    get showGatewaySelect() {
        return this.compareNetworks && this.localContainers.length > 0
    }

    // 用户选择或自动识别的网关容器
    get gatewayContainer() {
        if (this.gatewayKey) {
            return this.localContainers.find(target => target.key === this.gatewayKey)
        }
        return this.gateway && suggestGatewayContainer(this.localContainers, this.gateway)
    }

    // 与网关所在网络重名的目标
    get conflictingKeys() {
        return gatewayNameConflicts(this.gatewayContainer, this.targets)
    }

    // 汇总当前地址的网关连通性和同名冲突提示。
    get selectedHint(): NetworkHint | undefined {
        const gateway = this.gatewayContainer
        const host = this.modelValue.trim()
        if (!this.gateway || !host) {
            return undefined
        }
        const matches = this.targets.filter(t => t.host === host && t.kind !== 'portmap' && (!this.activeTargetKey || t.key === this.activeTargetKey))
        if (!matches.length) {
            return undefined
        }
        const [target] = matches
        const conflict = this.$t('存在同名目标，请确认网关解析到预期地址')
        if (matches.length > 1) {
            return { warning: true, text: conflict }
        }
        const duplicate = this.hasNameConflict(target)
        const hint = this.networkHint(target)
        if (!gateway || !hint) {
            return { warning: duplicate, text: duplicate ? conflict : this.$t('未确认网关网络，请核对名称解析和端口') }
        }
        const label = this.gatewayKey ? gateway.host : this.$t('{0}（推测）', gateway.host)
        const detail = hint.warning ? this.$t('按容器名访问可能失败') : this.$t('未测试连通性')
        return {
            warning: hint.warning || duplicate,
            text: [this.$t('网关') + ' ' + label, hint.text, duplicate ? conflict : detail].join(' · '),
        }
    }

    // 当前来源下的目标
    get sourceTargets(): UpstreamTarget[] {
        const filter = this.effectiveFilter
        return filter === 'all' ? this.targets : this.targets.filter(target => targetSource(target) === filter)
    }

    // 可筛选的网络及目标数量
    get networkOptions() {
        const counts = new Map<string, number>()
        for (const target of this.sourceTargets) {
            for (const name of new Set(target.networks)) {
                if (name) {
                    counts.set(name, (counts.get(name) ?? 0) + 1)
                }
            }
        }
        return [...counts].sort(([a, countA], [b, countB]) => countB - countA || a.localeCompare(b))
    }

    // 实际生效的网络筛选，来源变化后失效
    get effectiveNetwork() {
        const available = this.activeFilter === this.effectiveFilter && this.networkOptions.some(([name]) => name === this.activeNetwork)
        return available ? this.activeNetwork : ''
    }

    // 按来源与网络筛选后的目标
    get filteredTargets() {
        const network = this.effectiveNetwork
        return network ? this.sourceTargets.filter(t => t.networks?.includes(network)) : this.sourceTargets
    }

    // 可选的目标
    get selectableTargets(): UpstreamTarget[] {
        return this.filteredTargets.filter(t => t.selectable)
    }

    // 网关无法访问的目标
    get unreachableTargets(): UpstreamTarget[] {
        return this.filteredTargets.filter(t => !t.selectable)
    }

    // 按来源统计目标数量，节点重名时在标签后附加节点 ID。
    get sourceTabs() {
        const tabs = new Map<UpstreamTargetFilter, TargetTab>()
        const names = new Set([this.$t('全部')])
        const duplicates = new Set<string>()
        for (const target of this.targets) {
            const value = targetSource(target)
            const tab = tabs.get(value)
            if (tab) {
                tab.count++
                continue
            }
            let label: string
            if (value === 'local') {
                label = this.$t('本机')
            } else if (value === 'swarm') {
                label = 'Swarm'
            } else if (value === 'portmap') {
                label = this.$t('端口转发')
            } else {
                label = target.nodeId === '' ? this.$t('中控') : target.nodeName || target.nodeId || this.$t('其他节点')
            }
            if (names.has(label)) {
                duplicates.add(label)
            }
            names.add(label)
            tabs.set(value, { value, label, count: 1, nodeId: value.startsWith('remote:') ? target.nodeId : undefined })
        }
        for (const tab of tabs.values()) {
            if (tab.nodeId && duplicates.has(tab.label)) {
                tab.label += ` · ${tab.nodeId}`
            }
        }
        return tabs
    }

    // 来源标签，只有一种来源时不显示
    get visibleTabs(): TargetTab[] {
        const tabs = this.sourceTabs
        return tabs.size > 1 ? [{ value: 'all', label: this.$t('全部'), count: 0 }, ...tabs.values()] : []
    }

    // 实际生效的来源筛选
    get effectiveFilter(): UpstreamTargetFilter {
        return this.visibleTabs.some(tab => tab.value === this.activeFilter) ? this.activeFilter : 'all'
    }

    // 与当前主机和端口对应的目标
    get activeTargetKey() {
        const host = this.modelValue.trim()
        const port = this.port.trim()
        const selected = this.targets.find(t => t.key === this.selectedKey && t.host === host)
        if (selected && (selected.kind !== 'portmap' || selected.defaultPort === port)) {
            return selected.key
        }
        const rules = this.targets.filter(t => t.kind === 'portmap' && t.host === host && t.defaultPort === port)
        return rules.length === 1 ? rules[0].key : ''
    }

    // 判断目标名称是否存在解析冲突
    hasNameConflict(target: UpstreamTarget) {
        return target.conflict || this.conflictingKeys.has(target.key)
    }

    // 说明目标与网关的网络关系，提示按名称访问是否可能失败。
    networkHint(target: UpstreamTarget): NetworkHint | undefined {
        const gateway = this.gatewayContainer
        if (!gateway || target.kind === 'portmap') {
            return
        }
        const result = compareGatewayNetworks(gateway, target)
        switch (result.kind) {
            case 'shared':
                return { warning: false, text: this.$t('共同网络 {0}', result.names.join(', ')) }
            case 'system':
                return { warning: true, text: this.$t('仅共享系统网络 {0}', result.names.join(', ')) }
            case 'mode':
                return { warning: true, text: this.$t('网关使用 {0} 网络', result.mode) }
            case 'unknown':
                return { warning: true, text: this.$t('网络信息不足') }
            case 'separate':
                return { warning: true, text: this.$t('未发现共同网络') }
        }
    }

    // 切换来源并清除网络筛选
    selectSource(value: UpstreamTargetFilter) {
        if (value !== this.effectiveFilter) {
            this.activeFilter = value
            this.activeNetwork = ''
        }
    }

    // 判断目标是否匹配搜索词
    matchesQuery(target: UpstreamTarget, query: string): boolean {
        if (!query) {
            return true
        }
        return target.searchText.includes(query)
    }

    // 搜索可选目标
    matchingSelectable(query: string): UpstreamTarget[] {
        return this.selectableTargets.filter(t => this.matchesQuery(t, query))
    }

    // 搜索不可访问的目标
    matchingUnreachable(query: string): UpstreamTarget[] {
        return this.unreachableTargets.filter(t => this.matchesQuery(t, query))
    }

    // 目标类型对应的图标
    iconFor(kind: UpstreamTargetKind): string {
        if (kind === 'swarm_service') {
            return 'fa-cubes'
        }
        if (kind === 'remote_overlay') {
            return 'fa-server'
        }
        if (kind === 'portmap') {
            return 'fa-shuffle'
        }
        return 'fa-cube'
    }

    // 按来源分组匹配的可选目标。
    groupedSelectable(query: string): TargetGroup[] {
        const groups = new Map<string, TargetGroup>()
        for (const target of this.matchingSelectable(query)) {
            const key = targetSource(target)
            let group = groups.get(key)
            if (!group) {
                group = {
                    key,
                    label: target.kind === 'swarm_service' ? this.$t('Swarm 服务') : this.sourceTabs.get(key)?.label ?? target.nodeId,
                    icon: this.iconFor(target.kind),
                    items: [],
                }
                groups.set(key, group)
            }
            group.items.push(target)
        }
        return Array.from(groups.values())
    }

    // 选项值，用于标记当前选中的目标
    optionValue(target: UpstreamTarget) {
        if (this.activeTargetKey) {
            return this.activeTargetKey === target.key ? target.host : null
        }
        return target.kind === 'portmap' ? null : target.host
    }

    // 目标端口的简要说明
    portHint(target: UpstreamTarget): string {
        if (target.ports.length === 0) {
            return ''
        }
        if (target.ports.length === 1) {
            return `:${target.ports[0].port}`
        }
        return `:${target.ports[0].port} +${target.ports.length - 1}`
    }

    // 手动输入主机地址
    updateHost(host: string) {
        // 直接按 Enter 也会收到原值。只在 Host 改变时通知表单，保留所选实例和端口。
        if (host !== this.modelValue) {
            this.$emit('update:modelValue', host)
        }
    }

    // 选择目标并通知父组件
    handleSelect(target: UpstreamTarget, select: (val: string) => void) {
        if (this.disabled || !target.selectable) {
            return
        }
        // 显式选中另一个同名目标时，仍需交付带节点标识的完整实例。
        select(target.host)
        this.$emit('select-target', target)
    }

    // 搜索时自动展开不可访问的目标
    isUnreachableExpanded(query: string): boolean {
        return this.showUnreachable || query.length > 0
    }
}

export default toNative(UpstreamTargetSelect)
</script>

<template>
  <div class="min-w-0">
    <Combobox
      :model-value="modelValue"
      :placeholder="$t(placeholder)"
      :aria-label="ariaLabel"
      :disabled="disabled"
      show-all-on-open
      :min-width="340"
      max-height="420px"
      @update:model-value="updateHost"
    >
      <template #hint-extra="{ query }">
        <span class="text-xs text-slate-400">{{ matchingSelectable(query.toLowerCase()).length }} {{ $t('个匹配') }}</span>
      </template>

      <template #filters>
        <div v-if="visibleTabs.length || networkOptions.length || showGatewaySelect" class="select-search-header flex-col items-stretch">
          <div v-if="visibleTabs.length" role="group" :aria-label="$t('节点')" class="flex flex-wrap gap-1.5 max-h-24 overflow-y-auto" @mousedown.prevent>
            <button
              v-for="tab in visibleTabs"
              :key="tab.value"
              type="button"
              class="btn-proto inline-flex max-w-full items-center text-xs px-2 py-1"
              :class="effectiveFilter === tab.value ? 'btn-proto-active' : 'btn-proto-inactive'"
              :title="tab.label"
              :aria-pressed="effectiveFilter === tab.value"
              @click="selectSource(tab.value)"
            >
              <span class="truncate">{{ tab.label }}</span> <span v-if="tab.count" class="ml-1 shrink-0 opacity-75">{{ tab.count }}</span>
            </button>
          </div>
          <div v-if="networkOptions.length || showGatewaySelect" class="flex gap-2 text-xs text-slate-500">
            <label v-if="networkOptions.length" class="min-w-0 flex-1">
              <span class="block mb-1">{{ $t('筛选网络') }}</span>
              <select
                class="select-sm w-full"
                :aria-label="$t('网络')"
                :value="effectiveNetwork"
                @change="activeNetwork = ($event.target as HTMLSelectElement).value"
              >
                <option value="">{{ $t('全部') }}</option>
                <option v-for="[name, count] in networkOptions" :key="name" :value="name">{{ name }} ({{ count }})</option>
              </select>
            </label>
            <label v-if="showGatewaySelect" class="min-w-0 flex-1">
              <span class="block mb-1">{{ gatewayContainer && !gatewayKey ? $t('{0}（推测）', $t('对照网关')) : $t('对照网关') }}</span>
              <select
                class="select-sm w-full"
                :aria-label="$t('对照网关')"
                :title="gatewayContainer?.host"
                :value="gatewayContainer?.key || 'none'"
                @change="$emit('update:gatewayKey', ($event.target as HTMLSelectElement).value)"
              >
                <option value="none">{{ $t('不指定') }}</option>
                <option v-for="container in localContainers" :key="container.key" :value="container.key">{{ container.host }}</option>
              </select>
            </label>
          </div>
        </div>
      </template>

      <template #default="{ query, select, isSelected, optionAttrs }">
        <div v-for="group in groupedSelectable(query)" :key="group.key" class="select-group" :style="{ '--select-group-color': groupColor(group.key) }">
          <div class="select-search-header">
            <i class="fas text-xs select-group-icon" :class="group.icon" aria-hidden="true"></i>
            <span class="text-xs font-semibold text-slate-600 truncate" :title="group.label">{{ group.label }}</span>
            <span class="text-xs text-slate-400">{{ group.items.length }}</span>
          </div>
          <div class="select-list">
            <button
              v-for="target in group.items"
              :key="target.key"
              type="button"
              v-bind="optionAttrs(optionValue(target), target.key)"
              class="select-item select-item-primary relative"
              :disabled="disabled"
              @click="handleSelect(target, select)"
            >
              <div class="row-icon select-item-icon shrink-0">
                <i class="fas text-xs" :class="iconFor(target.kind)" aria-hidden="true"></i>
              </div>
              <div class="flex-1 min-w-0">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span class="text-sm font-medium text-slate-700 truncate" :title="target.title">{{ target.title }}</span>
                  <span v-if="target.kind === 'swarm_service'" class="badge-xs badge-primary shrink-0">Swarm</span>
                  <span v-if="hasNameConflict(target)" class="badge-xs badge-warning shrink-0">{{ $t('同名冲突') }}</span>
                </div>
                <div class="text-xs text-slate-400 truncate" :title="target.subtitle">
                  <i v-if="target.state === 'running'" class="fas fa-circle text-[6px] mr-1 text-emerald-500" aria-hidden="true"></i>
                  <span>{{ target.subtitle }}</span>
                  <span v-if="target.state && target.networks?.length"> · {{ target.networks.join(', ') }}</span>
                </div>
              </div>
              <span v-if="target.ports.length" class="shrink-0 font-mono text-xs text-slate-500">{{ portHint(target) }}</span>
              <span v-if="isSelected(optionValue(target))" class="select-item-corner" aria-hidden="true">
                <i class="fas fa-check"></i>
              </span>
            </button>
          </div>
        </div>

        <div v-if="matchingUnreachable(query).length > 0" class="select-group">
          <button
            type="button"
            class="select-search-header w-full text-left justify-between hover:bg-slate-100 transition-colors"
            :aria-expanded="isUnreachableExpanded(query)"
            @mousedown.prevent
            @click="showUnreachable = !showUnreachable"
          >
            <span class="inline-info text-xs font-medium text-slate-500">
              <i class="fas fa-circle-info text-xs shrink-0" aria-hidden="true"></i>
              <span class="truncate">{{ $t('暂不可选的远程容器 ({0})', matchingUnreachable(query).length) }}</span>
            </span>
            <i class="fas text-[10px] text-slate-400 shrink-0" :class="isUnreachableExpanded(query) ? 'fa-chevron-up' : 'fa-chevron-down'" aria-hidden="true"></i>
          </button>
          <div v-if="isUnreachableExpanded(query)" class="select-list">
            <button
              v-for="target in matchingUnreachable(query)"
              :key="target.key"
              type="button"
              disabled
              class="select-item opacity-60 cursor-not-allowed"
            >
              <div class="row-icon bg-slate-100 text-slate-400 shrink-0">
                <i class="fas fa-cube text-xs" aria-hidden="true"></i>
              </div>
              <div class="flex-1 min-w-0">
                <div class="text-sm font-medium text-slate-500 truncate">{{ target.title }}</div>
                <div class="text-xs text-slate-400 truncate">{{ target.subtitle }}</div>
              </div>
              <span v-if="target.disabledReason" class="badge-xs badge-muted shrink-0">{{ $t(target.disabledReason) }}</span>
            </button>
          </div>
        </div>
      </template>

      <template #empty="{ query }">
        <div v-if="matchingSelectable(query.toLowerCase()).length === 0 && matchingUnreachable(query.toLowerCase()).length === 0" class="select-empty">
          <i class="fas fa-search select-empty-icon" aria-hidden="true"></i>
          <p class="empty-state-description">{{ selectableTargets.length === 0 ? $t('无可用上游目标') : $t('无匹配上游目标') }}</p>
        </div>
      </template>

      <template #footer>
        <div v-if="selectableTargets.length > 0 || remoteLoading" class="select-footer gap-2">
          <span class="text-xs text-slate-400">{{ $t('共') }} <strong class="text-slate-700">{{ selectableTargets.length }}</strong> {{ $t('个可选目标') }}</span>
          <span v-if="remoteLoading" class="text-xs text-slate-400 flex items-center gap-1.5">
            <i class="fas fa-spinner fa-spin text-[10px]" aria-hidden="true"></i>
            {{ $t('正在加载其他节点...') }}
          </span>
          <span v-else-if="compareNetworks" class="text-xs text-slate-500">{{ gatewayContainer ? $t('仅比对网络，未测试连通性') : $t('未确认网关网络') }}</span>
        </div>
      </template>
    </Combobox>
    <p v-if="selectedHint" role="status" class="mt-1 text-xs wrap-anywhere" :class="selectedHint.warning ? 'text-amber-700' : 'text-slate-500'">
      <i class="fas mr-1" :class="selectedHint.warning ? 'fa-triangle-exclamation' : 'fa-circle-info'" aria-hidden="true"></i>
      {{ selectedHint.text }}
    </p>
  </div>
</template>
