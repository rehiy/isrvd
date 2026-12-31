<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

@Component({ emits: ['update:modelValue'] })
class ToggleCard extends Vue {
  @Prop({ type: Boolean, default: false }) modelValue!: boolean
  @Prop({ type: String, required: true }) label!: string
  @Prop({ type: String, default: '' }) desc!: string
  @Prop({ type: Boolean, default: false }) violet!: boolean
  @Prop({ type: Boolean, default: false }) disabled!: boolean
  @Prop({ type: Boolean, default: false }) alwaysExpanded!: boolean

  // 是否有展开内容
  get hasBody(): boolean {
    return !!this.$slots.default
  }

  // 是否有说明
  get hasDesc(): boolean {
    return !!this.$slots.desc || !!this.desc
  }

  // 切换开关
  toggle() {
    if (this.disabled) {
      return
    }
    this.$emit('update:modelValue', !this.modelValue)
  }
}

export default toNative(ToggleCard)
</script>

<template>
  <div :class="hasBody ? ['toggle-expand-card', { 'toggle-expand-card-open': modelValue || alwaysExpanded }] : 'toggle-row'">
    <div :class="hasBody ? 'toggle-row' : 'contents'">
      <div class="min-w-0 flex-1">
        <slot name="label">
          <span class="text-sm text-slate-600">{{ label }}</span>
        </slot>
        <p v-if="hasDesc" class="text-xs text-slate-400 mt-0.5">
          <slot name="desc">
            {{ desc }}
          </slot>
        </p>
      </div>
      <slot name="control">
        <button
          type="button"
          class="toggle"
          :class="{ 'toggle-on': modelValue, 'toggle-violet': violet, 'opacity-50 cursor-not-allowed': disabled }"
          :disabled="disabled"
          role="switch"
          :aria-label="label"
          :aria-checked="modelValue"
          @click="toggle"
        >
          <span class="toggle-thumb" />
        </button>
      </slot>
    </div>
    <div v-if="hasBody && (modelValue || alwaysExpanded)" class="toggle-expand-body">
      <slot />
    </div>
  </div>
</template>
