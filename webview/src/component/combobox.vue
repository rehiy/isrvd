<script lang="ts">
import { useId } from 'vue'
import { Component, Prop, Ref, Setup, Vue, Watch, toNative } from 'vue-facing-decorator'

import Dropdown from '@/component/dropdown.vue'

@Component({
    components: { Dropdown },
    emits: ['update:modelValue']
})
class Combobox extends Vue {
    // ─── Props ───
    @Prop({ type: [String, Array], default: '' }) readonly modelValue!: string | string[]
    @Prop({ type: Boolean, default: false }) readonly multiple!: boolean
    @Prop({ type: String, default: undefined }) readonly selectionSummary!: string | undefined
    @Prop({ type: String, default: '' }) readonly placeholder!: string
    @Prop({ type: String, default: '' }) readonly searchPlaceholder!: string
    @Prop({ type: String, default: undefined }) readonly id!: string | undefined
    @Prop({ type: String, default: '' }) readonly ariaLabel!: string
    @Prop({ type: Boolean, default: false }) readonly disabled!: boolean
    @Prop({ type: Boolean, default: false }) readonly required!: boolean
    @Prop({ type: Boolean, default: true }) readonly allowCustom!: boolean
    @Prop({ type: Boolean, default: false }) readonly showAllOnOpen!: boolean
    @Prop({ type: Number, default: 0 }) readonly minWidth!: number
    @Prop({ type: String, default: '320px' }) readonly maxHeight!: string
    @Prop({ type: String, default: 'match' }) readonly align!: 'left' | 'right' | 'match' | 'match-right'

    @Prop({ type: Function, default: () => 'bg-slate-100 text-slate-700 border border-slate-200' })
    readonly tagClass!: (val: string) => string

    @Prop({ type: Function, default: () => false }) readonly tagDisabled!: (val: string) => boolean

    // ─── Refs ───
    @Ref readonly optionsRef!: HTMLDivElement
    @Ref readonly filtersRef!: HTMLDivElement | undefined
    @Ref readonly inputRef!: HTMLInputElement | undefined
    @Ref readonly compactTrigger!: HTMLButtonElement | undefined
    @Ref readonly compactFooter!: HTMLDivElement | undefined

    // ─── 数据属性 ───
    @Setup(useId) readonly optionsId!: string

    dropdownOpen = false
    searchQuery = ''
    queryEdited = false
    justSelected = false
    activeOptionId = ''

    // ─── 计算属性 ───
    // 多选模式下的已选值
    get selected(): string[] {
        if (!this.multiple) {
            return []
        }
        return Array.isArray(this.modelValue) ? this.modelValue : []
    }

    // 单选模式下的当前值
    get singleValue(): string {
        if (this.multiple) {
            return ''
        }
        return typeof this.modelValue === 'string' ? this.modelValue : ''
    }

    // 是否为紧凑模式：只显示摘要按钮，展开后再搜索
    get compact() {
        return this.selectionSummary !== undefined
    }

    // 实际用于筛选的搜索词；首次展开且未编辑时可显示全部选项
    get filterQuery(): string {
        return this.showAllOnOpen && !this.queryEdited ? '' : this.searchQuery.trim()
    }

    // 传给选项插槽的小写搜索词
    get optionQuery() {
        return this.filterQuery.toLowerCase()
    }

    // 紧凑模式搜索框的无障碍名称
    get compactSearchLabel() {
        return this.$t(this.searchPlaceholder || '搜索选项')
    }

    // 输入框的 combobox 无障碍属性
    get inputAttrs() {
        return {
            type: 'text',
            role: 'combobox',
            'aria-expanded': this.dropdownOpen,
            'aria-controls': this.dropdownOpen ? this.optionsId : undefined,
            'aria-activedescendant': this.activeOptionId || undefined,
            'aria-autocomplete': 'list',
            disabled: this.disabled,
        } as const
    }

    // 多选且已有选中项时改用搜索提示
    get effectivePlaceholder(): string {
        if (!this.multiple) {
            return this.placeholder
        }
        if (this.selected.length === 0) {
            return this.placeholder
        }
        return this.searchPlaceholder || this.$t('搜索...')
    }

    // ─── 监听器 ───
    // ─── 监听器（仅单选需要回填） ───
    // 单选值被外部修改时同步输入框
    @Watch('modelValue')
    onModelValueChange() {
        if (this.multiple) {
            return
        }
        if (this.singleValue !== this.searchQuery) {
            this.searchQuery = this.singleValue
        }
    }

    // 下拉关闭时清理搜索状态；单选未确认选择则恢复原值。
    @Watch('dropdownOpen')
    onDropdownOpenChange(open: boolean) {
        this.activeOptionId = ''
        if (!open) {
            this.queryEdited = false
        }
        if (this.multiple) {
            if (!open) {
                this.searchQuery = ''
            }
            return
        }
        if (!open) {
            // 关闭时：未通过点选确认则恢复显示原值
            if (!this.justSelected) {
                this.searchQuery = this.singleValue
            }
            this.justSelected = false
        }
    }

    // 搜索词变化后清除键盘高亮项
    @Watch('searchQuery')
    onSearchQueryChange() {
        this.activeOptionId = ''
    }

    // 禁用时收起下拉框
    @Watch('disabled')
    onDisabledChange(disabled: boolean) {
        if (disabled) {
            this.dropdownOpen = false
        }
    }

    // ─── 方法 ───
    // 判断选项是否已选中
    isSelected(value: string | null) {
        return value !== null && (this.multiple ? this.selected.includes(value) : this.singleValue === value)
    }

    // 选项的无障碍属性
    optionAttrs(value: string | null, key = value ?? '') {
        const id = this.optionsId + '-' + encodeURIComponent(key)
        return {
            id,
            role: 'option',
            tabindex: -1,
            'aria-selected': this.isSelected(value),
            'data-active': this.activeOptionId === id ? '' : undefined,
        }
    }

    // 选中或取消选项；单选直接赋值，多选切换该项。
    select(value: string) {
        if (this.disabled) {
            return
        }
        if (this.multiple) {
            const v = value.trim()
            if (!v) {
                return
            }
            if (this.selected.includes(v) && this.tagDisabled(v)) {
                return
            }
            const next = this.selected.includes(v)
                ? this.selected.filter(x => x !== v)
                : [...this.selected, v]
            this.$emit('update:modelValue', next)
            this.searchQuery = ''
            return
        }
        this.$emit('update:modelValue', value)
        this.searchQuery = value
        this.justSelected = true
        this.dropdownOpen = false
    }

    // 移除一个已选标签
    removeTag(value: string) {
        if (!this.multiple || this.disabled || this.tagDisabled(value)) {
            return
        }
        this.$emit('update:modelValue', this.selected.filter(x => x !== value))
    }

    // 清空多选结果，保留不可移除的标签。
    async clearAll() {
        if (!this.multiple || this.disabled) {
            return
        }
        const next = this.selected.filter(value => this.tagDisabled(value))
        if (next.length !== this.selected.length) {
            this.$emit('update:modelValue', next)
            if (this.compact) {
                await this.$nextTick()
                if (this.dropdownOpen) {
                    this.focusInput()
                }
            }
        }
    }

    // 处理输入：单选模式直接作为当前值，并展开下拉框
    handleInput() {
        if (this.disabled) {
            return
        }
        this.queryEdited = true
        if (!this.multiple) {
            this.$emit('update:modelValue', this.searchQuery)
        }
        if (!this.dropdownOpen) {
            this.dropdownOpen = true
        }
    }

    // 提交输入框内容：多选追加自定义值，单选直接采用。
    handleEnter() {
        if (this.disabled) {
            return
        }
        const v = this.searchQuery.trim()
        if (this.multiple) {
            if (!this.allowCustom) {
                return
            }
            if (!v) {
                return
            }
            if (!this.selected.includes(v)) {
                this.$emit('update:modelValue', [...this.selected, v])
            }
            this.searchQuery = ''
            return
        }
        this.justSelected = true
        this.select(v)
    }

    // 处理输入框的选项导航、确认、关闭和 Tab 焦点流转。
    async handleKeydown(event: KeyboardEvent) {
        if (this.disabled || event.isComposing) {
            return
        }
        if (event.key === 'Tab') {
            const selector = 'button:enabled, select:enabled'
            const nextControl = this.filtersRef?.querySelector<HTMLElement>(selector)
                ?? this.compactFooter?.querySelector<HTMLElement>(selector)
            if (this.dropdownOpen && !event.shiftKey && nextControl) {
                event.preventDefault()
                nextControl.focus({ preventScroll: true })
                return
            }
            this.closeDropdown()
            if (this.compact && event.shiftKey) {
                event.preventDefault()
            }
        } else if (event.key === 'Escape' && this.dropdownOpen) {
            event.preventDefault()
            this.closeDropdown()
        } else if (event.key === 'Enter') {
            event.preventDefault()
            const active = this.dropdownOpen && this.activeOptionId ? document.getElementById(this.activeOptionId) : null
            if (active && this.optionsRef?.contains(active) && !active.matches(':disabled, [aria-disabled="true"]')) {
                active.click()
            } else {
                this.handleEnter()
            }
        } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            event.preventDefault()
            this.dropdownOpen = true
            await this.$nextTick()
            if (!this.dropdownOpen || !this.optionsRef) {
                return
            }
            const options = Array.from(this.optionsRef.querySelectorAll<HTMLElement>('[role="option"]:not(:disabled):not([aria-disabled="true"])'))
            if (!options.length) {
                return
            }
            const index = options.findIndex(option => option.id === this.activeOptionId)
            const down = event.key === 'ArrowDown'
            const start = down ? 0 : options.length - 1
            const nextIndex = index < 0 ? start : Math.max(0, Math.min(index + (down ? 1 : -1), options.length - 1))
            const next = options[nextIndex]
            this.activeOptionId = next.id
            next.scrollIntoView({ block: 'nearest' })
        }
    }

    // 紧凑模式下展开并聚焦搜索框
    async openCompact() {
        this.dropdownOpen = true
        await this.$nextTick()
        if (this.dropdownOpen) {
            this.focusInput()
        }
    }

    // 聚焦输入框并展开选项
    focusInput() {
        if (this.disabled) {
            return
        }
        this.inputRef?.focus({ preventScroll: this.compact })
        this.dropdownOpen = true
    }

    // 收起下拉框，焦点回到触发按钮
    closeDropdown() {
        this.dropdownOpen = false
        this.compactTrigger?.focus({ preventScroll: true })
    }

    // 处理底部控件的键盘操作，使焦点可返回输入框或随 Tab 离开。
    handleFooterKeydown(event: KeyboardEvent) {
        if (event.isComposing) {
            return
        }
        if (event.key === 'Escape') {
            event.preventDefault()
            this.closeDropdown()
        } else if (event.key === 'Tab') {
            if (event.shiftKey) {
                event.preventDefault()
                this.focusInput()
            } else {
                this.closeDropdown()
            }
        }
    }

    // 收起选项但保留输入焦点
    closeFilters() {
        this.focusInput()
        this.dropdownOpen = false
    }

    // ─── 生命周期 ───
    mounted() {
        if (!this.multiple) {
            this.searchQuery = this.singleValue
        }
    }
}

export default toNative(Combobox)
</script>

<template>
  <Dropdown v-model:open="dropdownOpen" :min-width="minWidth" :max-height="maxHeight" :align="align">
    <template #trigger="{ open }">
      <button
        v-if="compact"
        ref="compactTrigger"
        type="button"
        class="select-sm w-full text-left"
        :disabled="disabled"
        :aria-label="ariaLabel ? `${$t(ariaLabel)}: ${selectionSummary}` : undefined"
        aria-haspopup="listbox"
        :aria-expanded="open"
        :aria-controls="open ? optionsId : undefined"
        @click="open ? dropdownOpen = false : openCompact()"
        @keydown.down.prevent="openCompact()"
      >
        {{ selectionSummary }}
      </button>
      <div
        v-else
        class="input flex items-center"
        :class="[
          open ? '!border-primary-400' : '',
          multiple ? 'flex-wrap gap-1.5 min-h-(--form-control-height)' : 'form-control gap-2',
          disabled ? 'cursor-not-allowed bg-slate-50 opacity-60' : 'cursor-text'
        ]"
        :aria-disabled="disabled"
        @click="focusInput"
      >
        <template v-if="multiple">
          <span v-for="tag in selected" :key="tag" :class="['inline-flex items-center gap-1 px-2.5 py-1 rounded-lg text-xs font-medium transition-all', tagClass(tag)]">
            <slot name="tag" :value="tag">{{ tag }}</slot>
            <button
              type="button"
              class="btn-tag-remove"
              :class="disabled || tagDisabled(tag) ? 'cursor-not-allowed opacity-50' : ''"
              :disabled="disabled || tagDisabled(tag)"
              :aria-label="$t('移除 {0}', tag)"
              @click.stop="removeTag(tag)"
            >
              <i class="fas fa-times text-[8px]"></i>
            </button>
          </span>
        </template>

        <input
          :id="id"
          ref="inputRef"
          v-model="searchQuery"
          v-bind="inputAttrs"
          class="flex-1 min-w-[80px] border-0 outline-none bg-transparent text-sm text-slate-700 placeholder:text-slate-400 p-0 focus:ring-0 focus:border-0 focus:shadow-none"
          :required="required && !multiple"
          :placeholder="$t(effectivePlaceholder)"
          :aria-label="ariaLabel || !id ? $t(ariaLabel || searchPlaceholder || placeholder || '搜索选项') : undefined"
          @focus="dropdownOpen = true"
          @input="handleInput"
          @keydown="handleKeydown"
        />

        <i v-if="!multiple" :class="['fas fa-chevron-down text-slate-400 text-xs transition-transform duration-200', open ? 'rotate-180' : '']"></i>
      </div>
    </template>

    <template #search-hint>
      <div v-if="compact" class="select-search-header">
        <input
          ref="inputRef"
          v-model="searchQuery"
          v-bind="inputAttrs"
          class="page-search-input w-full pl-3"
          :placeholder="compactSearchLabel"
          :aria-label="compactSearchLabel"
          @input="handleInput"
          @keydown="handleKeydown"
        />
      </div>
      <div v-if="filterQuery && allowCustom" class="px-3 py-2 bg-slate-50 border-b border-slate-100 flex items-center justify-between">
        <span class="text-xs text-slate-500">
          <template v-if="multiple">{{ $t('按 Enter 添加:') }} </template>
          <template v-else>{{ $t('使用:') }} </template>
          <code class="bg-slate-200 px-1.5 py-0.5 rounded text-slate-700">{{ filterQuery }}</code>
        </span>
        <slot name="hint-extra" :query="filterQuery" />
      </div>
      <div v-if="$slots.filters" ref="filtersRef" @keydown.esc.prevent="closeFilters">
        <slot name="filters" />
      </div>
    </template>

    <template #default>
      <div :id="optionsId" ref="optionsRef" class="combobox-options" role="listbox" :aria-label="$t(ariaLabel || searchPlaceholder || placeholder || '搜索选项')" :aria-multiselectable="multiple || undefined">
        <slot :query="optionQuery" :select="select" :selected="selected" :is-selected="isSelected" :option-attrs="optionAttrs" />
      </div>
    </template>

    <template #empty>
      <slot name="empty" :query="filterQuery" />
    </template>

    <template #footer>
      <div v-if="compact && $slots.footer" ref="compactFooter" @keydown="handleFooterKeydown">
        <slot name="footer" :selected="selected" :clear-all="clearAll" />
      </div>
      <slot v-else name="footer" :selected="selected" :clear-all="clearAll" />
    </template>
  </Dropdown>
</template>
