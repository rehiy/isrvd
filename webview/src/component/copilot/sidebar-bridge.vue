<script lang="ts">
import { onUnmounted, watchEffect } from 'vue'
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

// CopilotSidebar 的开合控制只在 toggle-button 插槽作用域内可得，
// 此桥接组件把 toggle/isOpen 同步进全局 store，供顶栏按钮调用。
@Component({
    expose: [],
    setup(props: Readonly<Pick<CopilotSidebarBridge, 'isOpen' | 'toggle'>>) {
        const { copilot } = usePortal()
        watchEffect(() => {
            copilot.bindSidebar({ isOpen: props.isOpen, toggle: props.toggle })
        })
        onUnmounted(copilot.unbindSidebar)
        return {}
    },
})
class CopilotSidebarBridge extends Vue {
    @Prop({ type: Boolean, required: true }) readonly isOpen!: boolean
    @Prop({ type: Function, required: true }) readonly toggle!: () => void
}

export default toNative(CopilotSidebarBridge)
</script>

<template>
  <span hidden></span>
</template>
