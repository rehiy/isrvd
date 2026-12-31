<script lang="ts">
import { useId } from 'vue'
import { Component, Prop, Setup, Vue, toNative } from 'vue-facing-decorator'

import type { UpstreamPortOption } from '@/helper/upstream-targets'

@Component({
    emits: ['update:modelValue']
})
class ContainerPortSelect extends Vue {
    @Prop({ type: String, default: '' }) readonly modelValue!: string
    @Prop({ type: Array, default: () => [] }) readonly portOptions!: UpstreamPortOption[]
    @Prop({ type: String, default: '80' }) readonly placeholder!: string
    @Setup(useId) readonly listId!: string

    // 是否有可选的端口映射
    get showSuggestions() {
        return this.portOptions.some(item => item.forwardName !== undefined)
    }

    // 去重并排序后的端口
    get ports() {
        // 不同节点的转发可能共用同一监听地址和端口。
        const seen = new Set<string>()
        return this.portOptions.filter(({ port, proto }) => {
            const key = `${port}/${proto}`
            return !seen.has(key) && seen.add(key)
        }).sort((a, b) => Number(a.port) - Number(b.port) || a.proto.localeCompare(b.proto))
    }
}

export default toNative(ContainerPortSelect)
</script>

<template>
  <input
    v-if="showSuggestions || ports.length === 0"
    type="text"
    inputmode="numeric"
    :list="showSuggestions ? listId : undefined"
    class="input"
    :value="modelValue"
    :placeholder="placeholder"
    @input="$emit('update:modelValue', ($event.target as HTMLInputElement).value)"
  />
  <select v-else class="input" :value="modelValue" @change="$emit('update:modelValue', ($event.target as HTMLSelectElement).value)">
    <option value="" disabled>{{ $t('选择端口') }}</option>
    <option v-for="item in ports" :key="item.port + '-' + item.proto" :value="item.port">
      {{ item.port }} / {{ item.proto }}
    </option>
  </select>
  <datalist v-if="showSuggestions" :id="listId">
    <option v-for="item in ports" :key="item.port" :value="item.port" :label="item.forwardName" />
  </datalist>
</template>
