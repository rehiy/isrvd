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

  get hasBody(): boolean {
    return !!this.$slots.default
  }

  get hasDesc(): boolean {
    return !!this.$slots.desc || !!this.desc
  }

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

<style scoped>
@reference "../assets/style.css";

@layer theme, base, components, utilities;

@layer components {
    .toggle-row {
        @apply flex items-center justify-between gap-4 rounded-xl border border-slate-200 px-4 py-3;
    }

    .toggle {
        @apply relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent bg-slate-200 transition-colors duration-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-indigo-500 focus-visible:ring-offset-2;
    }

    .toggle.toggle-on { @apply bg-indigo-500; }
    .toggle.toggle-violet { @apply focus-visible:ring-violet-500; }
    .toggle.toggle-violet.toggle-on { @apply bg-violet-500; }

    .toggle-thumb {
        @apply inline-block h-5 w-5 translate-x-0 transform rounded-full bg-white shadow ring-0 transition duration-200;
    }

    .toggle.toggle-on .toggle-thumb { @apply translate-x-5; }

    .toggle-expand-card {
        @apply rounded-xl;
    }

    /* 内容区可以嵌套 ToggleCard，必须用直接子选择器避免影响内层。 */
    .toggle-expand-card > .toggle-row {
        @apply border border-slate-200;
    }

    .toggle-expand-card-open {
        @apply border border-slate-300 rounded-xl overflow-hidden;
    }

    .toggle-expand-card-open > .toggle-row {
        @apply border-0 rounded-none bg-slate-50;
    }

    .toggle-expand-body {
        @apply px-4 pb-4 pt-3 border-t border-slate-100;
    }
}
</style>
