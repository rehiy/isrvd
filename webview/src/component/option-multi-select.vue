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

    // 已选值，写入时通知父组件
    get selection() {
        return this.modelValue
    }

    set selection(value: string[]) {
        this.$emit('update:modelValue', value)
    }

    // 已选项的摘要文案
    get selectionSummary() {
        if (this.modelValue.length === 1) {
            return this.labelFor(this.modelValue[0])
        }
        if (this.modelValue.length > 1) {
            return this.$t('选中的 {0} 项', this.modelValue.length)
        }
        return this.$t(this.placeholder)
    }

    // 按值索引的选项
    get optionsByValue() {
        return new Map(this.options.map(option => [option.value, option]))
    }

    // 选项的显示名称
    labelFor(value: string) {
        return this.optionsByValue.get(value)?.label ?? value
    }

    // 判断选项是否不可修改
    isOptionDisabled(value: string) {
        return Boolean(this.optionsByValue.get(value)?.disabled)
    }

    // 已选项中是否有可清除的
    hasClearableSelection(selected: string[]) {
        return selected.some(value => !this.isOptionDisabled(value))
    }

    // 按名称或值搜索选项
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
    v-model="selection"
    multiple
    :selection-summary="compact ? selectionSummary : undefined"
    :min-width="compact ? 192 : 0"
    :allow-custom="false"
    :disabled="disabled"
    :aria-label="ariaLabel"
    :placeholder="placeholder"
    :search-placeholder="searchPlaceholder"
    :tag-disabled="isOptionDisabled"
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
