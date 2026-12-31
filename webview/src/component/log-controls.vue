<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

@Component({ emits: ['tail-change', 'toggle'] })
class LogControls extends Vue {
    @Prop({ type: String, required: true }) readonly tail!: string
    @Prop({ type: Boolean, required: true }) readonly active!: boolean
    @Prop({ type: Boolean, default: false }) readonly mobile!: boolean

    tails = [
        { value: '50', label: '显示 50 行', short: '50 行' },
        { value: '100', label: '显示 100 行', short: '100 行' },
        { value: '200', label: '显示 200 行', short: '200 行' },
        { value: '500', label: '显示 500 行', short: '500 行' },
        { value: '1000', label: '显示 1000 行', short: '1000 行' },
    ]

    // 连接按钮的文案
    get connectionAction() {
        return this.active ? '停止' : '连接'
    }
}

export default toNative(LogControls)
</script>

<template>
  <select :value="tail" class="select-sm" :class="{ 'w-28': !mobile }" :aria-label="$t('日志行数')" @change="$emit('tail-change', ($event.target as HTMLSelectElement).value)">
    <option v-for="item in tails" :key="item.value" :value="item.value">
      {{ $t(mobile ? item.short : item.label) }}
    </option>
  </select>
  <button
    type="button"
    class="btn"
    :class="[active ? 'btn-secondary' : 'btn-emerald', { 'btn-square': mobile }]"
    :title="mobile ? $t(connectionAction) : undefined"
    :aria-label="$t(connectionAction)"
    @click="$emit('toggle')"
  >
    <i class="fas" :class="[active ? 'fa-stop' : 'fa-play', { 'text-sm': mobile }]" aria-hidden="true"></i>
    <template v-if="!mobile">{{ $t(connectionAction) }}</template>
  </button>
</template>
