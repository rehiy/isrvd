<script lang="ts">
import { useId } from 'vue'
import { Component, Prop, Setup, Vue, toNative } from 'vue-facing-decorator'

import type { UpstreamPortOption } from '@/helper/upstream-targets'

@Component({
    emits: ['update:modelValue']
})
class ContainerPortSelect extends Vue {
    @Prop({ type: String, default: '' }) readonly modelValue!: string
    @Prop({ type: Array, default: () => [] }) readonly ports!: string[]
    @Prop({ type: Array, default: () => [] }) readonly portOptions!: UpstreamPortOption[]
    @Prop({ type: String, default: '80' }) readonly placeholder!: string
    @Prop({ type: Boolean, default: false }) readonly disabled!: boolean
    @Setup(useId) readonly listId!: string

    get showSuggestions() {
        return this.portOptions.some(item => item.forwardName !== undefined)
    }

    parsePort(raw: string): UpstreamPortOption | null {
        const [body, proto = 'tcp'] = raw.split('/')
        if (!body) {
            return null
        }
        // Docker 端口格式：[ip:]publicPort:privatePort
        // IPv6 通配地址可能为 :::8080:80，取最后一段作为端口号
        const port = body.split(':').pop()
        if (!port || !/^\d+$/.test(port)) {
            return null
        }
        return { port, proto }
    }

    get parsedPorts(): UpstreamPortOption[] {
        const seen = new Set<string>()
        const result: UpstreamPortOption[] = []
        if (this.portOptions.length > 0) {
            for (const item of this.portOptions) {
                if (!item.port || !/^\d+$/.test(item.port)) {
                    continue
                }
                const proto = item.proto || 'tcp'
                const key = item.port + '/' + proto
                if (seen.has(key)) {
                    continue
                }
                seen.add(key)
                result.push({ ...item, proto })
            }
            return result.sort((a, b) => Number(a.port) - Number(b.port) || a.proto.localeCompare(b.proto))
        }
        for (const raw of this.ports) {
            const item = this.parsePort(raw)
            if (!item) {
                continue
            }
            const key = item.port + '/' + item.proto
            if (seen.has(key)) {
                continue
            }
            seen.add(key)
            result.push(item)
        }
        return result.sort((a, b) => Number(a.port) - Number(b.port) || a.proto.localeCompare(b.proto))
    }
}

export default toNative(ContainerPortSelect)
</script>

<template>
  <input
    v-if="showSuggestions || parsedPorts.length === 0"
    type="text"
    inputmode="numeric"
    :list="showSuggestions ? listId : undefined"
    class="input"
    :value="modelValue"
    :placeholder="placeholder"
    :disabled="disabled"
    @input="$emit('update:modelValue', ($event.target as HTMLInputElement).value)"
  />
  <select v-else class="input" :value="modelValue" :disabled="disabled" @change="$emit('update:modelValue', ($event.target as HTMLSelectElement).value)">
    <option value="" disabled>{{ $t('选择端口') }}</option>
    <option v-for="item in parsedPorts" :key="item.port + '-' + item.proto" :value="item.port">
      {{ item.port }} / {{ item.proto }}<template v-if="item.label"> · {{ $t(item.label) }}</template>
    </option>
  </select>
  <datalist v-if="showSuggestions" :id="listId">
    <option v-for="item in parsedPorts" :key="item.port" :value="item.port" :label="item.forwardName" />
  </datalist>
</template>
