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

    // 是否已展开，仅影响窄工具栏内的桌面搜索框
    expanded = false

    // 指针是否按下，按下期间不收起，避免相邻按钮在点击完成前移位
    private pointerPressed = false
    private collapseTimer: ReturnType<typeof setTimeout> | undefined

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

    // 空搜索框失焦后可收起，由样式决定工具栏宽度是否需要
    get collapsed() {
        return this.typeToSearch && !this.expanded && !this.value
    }

    // 供快捷键定位搜索框的标记
    get searchAttr() {
        return this.searchKey || undefined
    }

    // 展开并聚焦搜索框。
    openSearch() {
        this.inputRef.focus()
    }

    // 延后到本次点击派发完再收起；指针仍按下时由松开事件触发。
    scheduleCollapse() {
        clearTimeout(this.collapseTimer)
        this.collapseTimer = setTimeout(() => {
            if (!this.pointerPressed && document.activeElement !== this.inputRef) {
                this.expanded = false
            }
        })
    }

    onPointerDown() {
        this.pointerPressed = true
    }

    onPointerUp() {
        this.pointerPressed = false
        this.scheduleCollapse()
    }

    mounted() {
        if (!this.typeToSearch) {
            return
        }
        window.addEventListener('pointerdown', this.onPointerDown, true)
        window.addEventListener('pointerup', this.onPointerUp, true)
        window.addEventListener('pointercancel', this.onPointerUp, true)
        if (!this.searchKey) {
            return
        }
        this.unbindTypeToSearchFocus = bindTypeToSearchFocus(() =>
            Array.from(document.querySelectorAll(`[data-page-search="${this.searchKey}"]`)) as HTMLInputElement[]
        )
    }

    unmounted() {
        window.removeEventListener('pointerdown', this.onPointerDown, true)
        window.removeEventListener('pointerup', this.onPointerUp, true)
        window.removeEventListener('pointercancel', this.onPointerUp, true)
        clearTimeout(this.collapseTimer)
        this.unbindTypeToSearchFocus?.()
        this.unbindTypeToSearchFocus = null
    }
}

export default toNative(PageSearch)
</script>

<template>
  <div class="page-search" :class="{ 'page-search-collapsed': collapsed }">
    <input ref="inputRef" v-model="value" class="search-input" :data-page-search="searchAttr" type="text" :placeholder="$t(placeholder)" :aria-label="$t(placeholder)" :class="inputClass" @focus="expanded = true" @blur="scheduleCollapse()" />
    <i class="page-search-icon fas fa-search absolute left-2.5 top-1/2 -translate-y-1/2 text-slate-400 text-xs"></i>
    <button v-if="collapsed" type="button" class="page-search-toggle btn btn-secondary btn-square" :title="$t(placeholder)" :aria-label="$t('搜索')" @click="openSearch()">
      <i class="fas fa-search text-sm"></i>
    </button>
  </div>
</template>
