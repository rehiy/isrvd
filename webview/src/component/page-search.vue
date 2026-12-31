<script lang="ts">
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import { bindTypeToSearchFocus } from '@/helper/dom'

@Component({
    emits: ['update:modelValue']
})
class PageSearch extends Vue {
    @Prop({ type: String, default: '' }) readonly modelValue!: string
    @Prop({ type: String, default: '搜索...' }) readonly placeholder!: string
    @Prop({ type: String, default: '' }) readonly searchKey!: string
    @Prop({ type: String, default: 'w-48' }) readonly widthClass!: string
    @Prop({ type: String, default: 'primary' }) readonly focusColor!: string
    @Prop({ type: Boolean, default: false }) readonly typeToSearch!: boolean

    @Ref readonly inputRef!: HTMLInputElement

    private unbindTypeToSearchFocus: (() => void) | null = null

    // 聚焦时展开，点击其他位置后收起
    expanded = false

    // 搜索词，写入时通知父组件
    get value() {
        return this.modelValue
    }

    set value(value: string) {
        this.$emit('update:modelValue', value)
    }

    // 组合搜索框样式，聚焦边框随主题色变化。
    get inputClass() {
        const focusClass = {
            primary: 'focus:ring-primary-500',
            blue: 'focus:ring-blue-500',
            indigo: 'focus:ring-indigo-500',
            violet: 'focus:ring-violet-500',
            purple: 'focus:ring-purple-500',
            cyan: 'focus:ring-cyan-500',
            emerald: 'focus:ring-emerald-500',
            amber: 'focus:ring-amber-500',
            rose: 'focus:ring-rose-500',
            orange: 'focus:ring-orange-500'
        }[this.focusColor] || 'focus:ring-primary-500'
        return [this.widthClass, focusClass]
    }

    // 仅桌面搜索框在没有搜索词时收起，是否生效由样式按工具栏宽度决定
    get open() {
        return !this.typeToSearch || this.expanded || !!this.value
    }

    // 供快捷键定位搜索框的标记
    get searchAttr() {
        return this.searchKey || undefined
    }

    // 随 click 而非 blur 收起，避免正要点击的按钮在松开前移位
    collapse() {
        if (document.activeElement !== this.inputRef) {
            this.expanded = false
        }
    }

    mounted() {
        if (!this.typeToSearch || !this.searchKey) {
            return
        }
        window.addEventListener('click', this.collapse, true)
        this.unbindTypeToSearchFocus = bindTypeToSearchFocus(() =>
            Array.from(document.querySelectorAll(`[data-page-search="${this.searchKey}"]`)) as HTMLInputElement[]
        )
    }

    unmounted() {
        window.removeEventListener('click', this.collapse, true)
        this.unbindTypeToSearchFocus?.()
        this.unbindTypeToSearchFocus = null
    }
}

export default toNative(PageSearch)
</script>

<template>
  <div class="page-search" :class="{ 'page-search-open': open }">
    <input ref="inputRef" v-model="value" class="search-input" :data-page-search="searchAttr" type="text" :placeholder="$t(placeholder)" :aria-label="$t(placeholder)" :class="inputClass" @focus="expanded = true" />
    <i class="fas fa-search absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400 text-xs"></i>
    <button v-if="!open" type="button" class="btn btn-secondary btn-square" :title="$t(placeholder)" :aria-label="$t('搜索')" @click="inputRef.focus()">
      <i class="fas fa-search text-sm"></i>
    </button>
  </div>
</template>
