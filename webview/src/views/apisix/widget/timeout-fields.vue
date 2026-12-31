<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

type TimeoutValue = string | number

@Component({
    emits: ['update:connect', 'update:send', 'update:read']
})
class TimeoutFields extends Vue {
    @Prop({ required: true }) connect!: TimeoutValue
    @Prop({ required: true }) send!: TimeoutValue
    @Prop({ required: true }) read!: TimeoutValue
    @Prop({ type: Boolean, default: false }) hideLegend!: boolean
    @Prop({ type: Boolean, default: false }) routeOverride!: boolean

    // 连接超时
    get connectValue() { return this.connect }
    set connectValue(value: TimeoutValue) { this.$emit('update:connect', value) }

    // 发送超时
    get sendValue() { return this.send }
    set sendValue(value: TimeoutValue) { this.$emit('update:send', value) }

    // 读取超时
    get readValue() { return this.read }
    set readValue(value: TimeoutValue) { this.$emit('update:read', value) }
}

export default toNative(TimeoutFields)
</script>

<template>
  <fieldset class="min-w-0">
    <legend :class="hideLegend ? 'sr-only' : 'form-label'">{{ routeOverride ? $t('路由级超时（秒）') : $t('超时时间（秒）') }}</legend>
    <div class="grid grid-cols-1 md:grid-cols-3 gap-2">
      <label class="block">
        <span class="form-label">{{ $t('连接超时') }}</span>
        <input v-model.number="connectValue" type="number" min="0" class="input" />
      </label>
      <label class="block">
        <span class="form-label">{{ $t('写入超时') }}</span>
        <input v-model.number="sendValue" type="number" min="0" class="input" />
      </label>
      <label class="block">
        <span class="form-label">{{ $t('读取超时') }}</span>
        <input v-model.number="readValue" type="number" min="0" class="input" />
      </label>
    </div>
    <p class="form-help">{{ routeOverride ? $t('路由级超时优先于上游超时；全部留空则取消覆盖') : $t('留空或 0 表示使用 APISIX 默认超时（单位：秒）') }}</p>
  </fieldset>
</template>
