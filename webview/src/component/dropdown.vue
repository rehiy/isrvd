<script lang="ts">
import { nextTick } from 'vue'
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

@Component({
    emits: ['update:open']
})
class Dropdown extends Vue {
    @Prop({ type: Boolean, default: false }) readonly open!: boolean
    @Prop({ type: String, default: 'auto' }) readonly placement!: string
    @Prop({ type: Number, default: 6 }) readonly offset!: number
    @Prop({ type: String, default: 'left' }) readonly align!: 'left' | 'right' | 'match' | 'match-right'
    @Prop({ type: String, default: undefined }) readonly maxWidth!: string | undefined
    @Prop({ type: Number, default: 0 }) readonly minWidth!: number
    @Prop({ type: String, default: '360px' }) readonly maxHeight!: string
    @Prop({ type: Boolean, default: false }) readonly closeOnClick!: boolean

    // ─── Refs ───
    @Ref readonly containerRef!: HTMLDivElement
    @Ref readonly panelRef!: HTMLDivElement

    // ─── 数据属性 ───
    actualPlacement = 'bottom'
    panelStyle: Record<string, string> = {}
    panelTarget: HTMLElement | string = 'body'

    // ─── 计算属性 ───
    // 展开状态，写入时通知父组件
    get isOpen() {
        return this.open
    }

    set isOpen(val: boolean) {
        this.$emit('update:open', val)
    }

    // ─── 监听器 ───
    // 展开时计算位置，收起时清除样式
    @Watch('open')
    onOpenChange(val: boolean) {
        if (val) {
            this.computePlacement()
        } else {
            this.panelStyle = {}
        }
    }

    // ─── 方法 ───
    // 按视口剩余空间计算面板的展开方向、位置和最大高度。
    async computePlacement() {
        await nextTick()
        if (!this.isOpen || !this.containerRef || !this.panelRef) {
            return
        }

        const rect = this.containerRef.getBoundingClientRect()
        const viewportHeight = window.innerHeight
        const viewportWidth = document.documentElement.clientWidth
        const gutter = 8
        const availableWidth = Math.max(0, viewportWidth - gutter * 2)

        // 计算上下空间
        const spaceBelow = viewportHeight - rect.bottom
        const spaceAbove = rect.top

        // 解析 maxHeight 以获取面板最大可能高度
        const panelMaxH = parseInt(this.maxHeight) || 360

        if (this.placement === 'auto') {
            // 根据面板实际高度（若有）或最大高度判断空间是否充足
            const panelH = this.panelRef?.offsetHeight || panelMaxH
            this.actualPlacement = (spaceBelow < panelH && spaceAbove > spaceBelow) ? 'top' : 'bottom'
        } else {
            this.actualPlacement = this.placement
        }

        // 计算 fixed 定位坐标
        const style: Record<string, string> = {
            left: gutter + 'px',
            width: this.align === 'match' || this.align === 'match-right' ? Math.max(rect.width, this.minWidth) + 'px' : 'max-content',
            maxWidth: this.maxWidth ? `min(${this.maxWidth}, ${availableWidth}px)` : availableWidth + 'px',
        }
        const ownerLayer = this.containerRef.closest<HTMLElement>('.modal-backdrop')?.style.getPropertyValue('--modal-layer')
        if (ownerLayer) {
            style['--dropdown-layer'] = `calc(var(--layer-modal) + ${ownerLayer} * 2 + 1)`
        }

        if (this.actualPlacement === 'top') {
            style.bottom = (viewportHeight - rect.top + this.offset) + 'px'
            // 上方展开时限制最大高度不超过上方可用空间
            const availableHeight = spaceAbove - this.offset
            style.maxHeight = Math.max(0, Math.min(panelMaxH, availableHeight)) + 'px'
        } else {
            style.top = (rect.bottom + this.offset) + 'px'
            // 下方展开时限制最大高度不超过下方可用空间
            const availableHeight = spaceBelow - this.offset
            style.maxHeight = Math.max(0, Math.min(panelMaxH, availableHeight)) + 'px'
        }

        this.panelStyle = style
        await nextTick()
        if (!this.isOpen || !this.panelRef) {
            return
        }

        const width = this.panelRef.getBoundingClientRect().width
        const left = this.align === 'right' || this.align === 'match-right' ? rect.right - width : rect.left
        this.panelStyle = { ...style, left: Math.max(gutter, Math.min(left, viewportWidth - gutter - width)) + 'px' }
    }

    // 点击组件外部时收起
    handleClickOutside(e: MouseEvent) {
        if (!this.containerRef) {
            return
        }
        const target = e.target as Node
        // 点击在容器外 且 不在面板内
        if (!this.containerRef.contains(target) && !(this.panelRef && this.panelRef.contains(target))) {
            this.isOpen = false
        }
    }

    // 页面滚动时收起，面板内部滚动除外
    handleScroll(e: Event) {
        // 如果滚动发生在面板内部，不关闭
        if (e.target instanceof Node && this.panelRef?.contains(e.target)) {
            return
        }
        if (this.isOpen) {
            this.isOpen = false
        }
    }

    // ─── 生命周期 ───
    mounted() {
        // 保持弹窗内的下拉控件在其焦点范围内，同时避开可滚动的表单主体。
        this.panelTarget = this.containerRef.closest<HTMLElement>('[role="dialog"]') ?? 'body'
        document.addEventListener('click', this.handleClickOutside, true)
        window.addEventListener('resize', this.handleScroll)
        document.addEventListener('scroll', this.handleScroll, true)
        if (this.isOpen) {
            void this.computePlacement()
        }
    }

    unmounted() {
        document.removeEventListener('click', this.handleClickOutside, true)
        window.removeEventListener('resize', this.handleScroll)
        document.removeEventListener('scroll', this.handleScroll, true)
    }
}

export default toNative(Dropdown)
</script>

<template>
  <div ref="containerRef" class="relative">
    <!-- 触发区域 -->
    <slot name="trigger" :open="isOpen" :toggle="() => isOpen = !isOpen" />
  </div>

  <Teleport :to="panelTarget">
    <Transition
      enter-active-class="transition duration-200 ease-out motion-reduce:transition-none"
      :enter-from-class="actualPlacement === 'top'
        ? 'opacity-0 translate-y-1'
        : 'opacity-0 -translate-y-1'"
      enter-to-class="opacity-100 translate-y-0"
      leave-active-class="transition duration-150 ease-in motion-reduce:transition-none"
      leave-from-class="opacity-100 translate-y-0"
      :leave-to-class="actualPlacement === 'top'
        ? 'opacity-0 translate-y-1'
        : 'opacity-0 -translate-y-1'"
    >
      <div
        v-if="isOpen"
        ref="panelRef"
        class="dropdown-panel"
        :style="panelStyle"
        @click="closeOnClick && (isOpen = false)"
      >
        <!-- 搜索提示条 -->
        <slot name="search-hint" />

        <!-- 分组列表 -->
        <div class="overflow-y-auto flex-1">
          <slot />
        </div>

        <!-- 空状态 -->
        <slot name="empty" />

        <!-- 底部统计栏 -->
        <slot name="footer" />
      </div>
    </Transition>
  </Teleport>
</template>
