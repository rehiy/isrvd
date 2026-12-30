<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import Combobox from '@/component/combobox.vue'

interface OptionMultiSelectItem {
    value: string
    label: string
    disabled?: boolean
}

@Component({
    components: { Combobox },
    emits: ['update:modelValue']
})
class OptionMultiSelect extends Vue {
    @Prop({ type: Array, default: () => [] }) readonly modelValue!: string[]
    @Prop({ type: Array, default: () => [] }) readonly options!: OptionMultiSelectItem[]
    @Prop({ type: String, default: '请选择...' }) readonly placeholder!: string
    @Prop({ type: String, default: '搜索选项...' }) readonly searchPlaceholder!: string
    @Prop({ type: String, default: '暂无可选项' }) readonly emptyText!: string
    @Prop({ type: String, default: '多选' }) readonly ariaLabel!: string
    @Prop({ type: Boolean, default: false }) readonly disabled!: boolean
    @Prop({ type: Boolean, default: false }) readonly compact!: boolean

    get selection() {
        return this.modelValue
    }

    set selection(value: string | string[]) {
        if (!this.disabled && Array.isArray(value)) {
            this.$emit('update:modelValue', value)
        }
    }

    get selectionSummary() {
        if (this.modelValue.length === 1) {
            return this.labelFor(this.modelValue[0])
        }
        if (this.modelValue.length > 1) {
            return this.$t('选中的 {0} 项', this.modelValue.length)
        }
        return this.$t(this.placeholder)
    }

    get optionsByValue() {
        return new Map(this.options.map(option => [option.value, option]))
    }

    labelFor(value: string) {
        return this.optionsByValue.get(value)?.label ?? value
    }

    isOptionDisabled(value: string) {
        return Boolean(this.optionsByValue.get(value)?.disabled)
    }

    hasClearableSelection(selected: string[]) {
        return selected.some(value => !this.isOptionDisabled(value))
    }

    filteredOptions(query: string) {
        if (!query) {
            return this.options
        }
        return this.options.filter(option =>
            option.label.toLowerCase().includes(query) || option.value.toLowerCase().includes(query)
        )
    }
}

export default toNative(OptionMultiSelect)
</script>

<template>
  <Combobox
    :model-value="modelValue"
    multiple
    :selection-summary="compact ? selectionSummary : undefined"
    :min-width="compact ? 192 : 0"
    :allow-custom="false"
    :disabled="disabled"
    :aria-label="ariaLabel"
    :placeholder="placeholder"
    :search-placeholder="searchPlaceholder"
    :tag-disabled="isOptionDisabled"
    @update:model-value="selection = $event"
  >
    <template #tag="{ value }">{{ labelFor(value) }}</template>

    <template #default="{ query, isSelected, optionAttrs }">
      <div v-if="filteredOptions(query).length" class="select-list">
        <label
          v-for="option in filteredOptions(query)"
          v-bind="optionAttrs(option.value)"
          :key="option.value"
          class="select-item select-item-primary relative cursor-pointer pr-7"
          :aria-disabled="disabled || option.disabled || undefined"
          :data-selected="isSelected(option.value)"
        >
          <input
            v-model="selection"
            type="checkbox"
            tabindex="-1"
            aria-hidden="true"
            class="sr-only"
            :value="option.value"
            :disabled="disabled || option.disabled"
          />
          <span class="item-title-sm min-w-0" :title="option.label">{{ option.label }}</span>
          <span v-if="isSelected(option.value)" class="select-item-corner" aria-hidden="true">
            <i class="fas fa-check"></i>
          </span>
        </label>
      </div>
      <div v-else class="empty-note">{{ $t(emptyText) }}</div>
    </template>

    <template #footer="{ selected, clearAll }">
      <div class="select-footer">
        <span class="text-xs text-slate-400" aria-live="polite">{{ $t('已选') }} {{ selected.length }} {{ $t('项') }}</span>
        <button v-if="!disabled && hasClearableSelection(selected)" type="button" class="btn-icon btn-icon-slate" :title="$t('清空')" :aria-label="$t('清空已选项')" @click="clearAll">
          <i class="fas fa-xmark text-xs"></i>
        </button>
      </div>
    </template>
  </Combobox>
</template>
