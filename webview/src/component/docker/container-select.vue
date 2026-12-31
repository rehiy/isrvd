<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import type { DockerContainerInfo } from '@/service/types'

import { stringColor } from '@/helper/format'

import Combobox from '@/component/combobox.vue'

interface HostGroup {
    network: string
    containers: DockerContainerInfo[]
}

@Component({
    components: { Combobox },
    emits: ['update:modelValue']
})
class ContainerSelect extends Vue {
    @Prop({ type: String, default: '' }) readonly modelValue!: string
    @Prop({ type: Array, default: () => [] }) readonly containers!: DockerContainerInfo[]
    @Prop({ type: String, default: '127.0.0.1、[::1] 或 容器名' }) readonly placeholder!: string
    @Prop({ type: Boolean, default: false }) readonly disabled!: boolean

    networkColor = stringColor

    // 容器状态对应的颜色
    stateColor(state: string) {
        if (state === 'running') {
            return 'text-emerald-500'
        }
        if (state === 'paused') {
            return 'text-amber-500'
        }
        return 'text-slate-400'
    }

    // 按名称搜索容器
    matchingContainers(query: string) {
        return query ? this.containers.filter(c => c.name.toLowerCase().includes(query)) : this.containers
    }

    // 按网络分组匹配的容器，加入多个网络的容器会出现在每个分组中。
    groupedBy(query: string): HostGroup[] {
        const groups: Record<string, HostGroup> = Object.create(null)
        for (const c of this.matchingContainers(query)) {
            const nets = c.networks?.length ? c.networks : [this.$t('默认')]
            for (const net of nets) {
                (groups[net] ||= { network: net, containers: [] }).containers.push(c)
            }
        }
        return Object.values(groups).sort((a, b) => {
            if (a.network === '默认') {
                return 1
            }
            if (b.network === '默认') {
                return -1
            }
            return a.network.localeCompare(b.network)
        })
    }
}

export default toNative(ContainerSelect)
</script>

<template>
  <Combobox :model-value="modelValue" :placeholder="$t(placeholder)" :disabled="disabled" @update:model-value="$emit('update:modelValue', $event)">
    <template #hint-extra="{ query }">
      <span class="text-xs text-slate-400">{{ matchingContainers(query.toLowerCase()).length }} {{ $t('个匹配') }}</span>
    </template>

    <template #default="{ query, select, isSelected, optionAttrs }">
      <div v-for="group in groupedBy(query)" :key="group.network" class="select-group" :style="{ '--select-group-color': networkColor(group.network) }">
        <div class="select-search-header">
          <i class="fas fa-network-wired text-xs select-group-icon"></i>
          <span class="text-xs font-semibold text-slate-600">{{ group.network }}</span>
          <span class="text-xs text-slate-400">{{ group.containers.length }}</span>
        </div>
        <div class="select-list">
          <button
            v-for="c in group.containers" :key="group.network + '-' + c.id" type="button"
            v-bind="optionAttrs(c.name, group.network + ':' + c.id)"
            class="select-item select-item-primary"
            :disabled="disabled" @click="select(c.name)"
          >
            <div class="row-icon select-item-icon">
              <i class="fas fa-cube text-xs"></i>
            </div>
            <div class="flex-1 min-w-0">
              <div class="text-sm font-medium text-slate-700 truncate">{{ c.name }}</div>
              <div class="text-xs text-slate-400 truncate">
                <i :class="['fas fa-circle text-[6px] mr-1', stateColor(c.state)]"></i>
                {{ c.state }} · {{ c.id }}
              </div>
            </div>
            <i v-if="isSelected(c.name)" class="fas fa-check text-primary-500 text-xs"></i>
          </button>
        </div>
      </div>
    </template>

    <template #empty="{ query }">
      <div v-if="matchingContainers(query.toLowerCase()).length === 0" class="select-empty">
        <i class="fas fa-search select-empty-icon"></i>
        <p class="empty-state-description">{{ containers.length === 0 ? $t('无可用容器') : $t('无匹配容器') }}</p>
      </div>
    </template>

    <template #footer>
      <div v-if="containers.length > 0" class="select-footer">
        <span class="text-xs text-slate-400">{{ $t('共') }} <strong class="text-slate-700">{{ containers.length }}</strong> {{ $t('个运行中容器') }}</span>
      </div>
    </template>
  </Combobox>
</template>
