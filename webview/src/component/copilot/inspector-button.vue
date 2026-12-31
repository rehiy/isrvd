<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

// 调试面板的元素名
const inspectorSelector = 'cpk-web-inspector'
// 隐藏悬浮按钮的样式 ID，避免重复注入
const launcherStyleID = 'isrvd-copilot-inspector-launcher'

type InspectorElement = HTMLElement & {
    openInspector?: (source: 'floating_button') => void
}

@Component({ expose: [] })
class InspectorButton extends Vue {
    // Inspector 仅在开发构建加载，入口位于聊天标题栏；其内置浮动启动器保持隐藏。
    readonly enabled = import.meta.env.DEV
    private documentObserver?: MutationObserver
    private shadowObserver?: MutationObserver
    private observedRoot?: ShadowRoot

    // 打开调试面板
    openInspector() {
        this.inspector()?.openInspector?.('floating_button')
    }

    // 查找调试面板元素
    private inspector(): InspectorElement | null {
        return document.querySelector<InspectorElement>(inspectorSelector)
    }

    // 隐藏调试面板自带的悬浮按钮
    private hideFloatingLauncher() {
        const root = this.inspector()?.shadowRoot
        if (!root || root.getElementById(launcherStyleID)) {
            return
        }

        const style = document.createElement('style')
        style.id = launcherStyleID
        style.textContent = '.console-button-wrapper { display: none !important; }'
        root.append(style)
    }

    // 监听调试面板重新渲染，持续隐藏悬浮按钮
    private observeInspector() {
        const root = this.inspector()?.shadowRoot
        if (!root || root === this.observedRoot) {
            return
        }

        this.shadowObserver?.disconnect()
        this.observedRoot = root
        this.shadowObserver = new MutationObserver(this.hideFloatingLauncher)
        this.shadowObserver.observe(root, { childList: true })
        this.hideFloatingLauncher()
    }

    mounted() {
        if (!this.enabled) {
            return
        }

        this.observeInspector()
        this.documentObserver = new MutationObserver(this.observeInspector)
        this.documentObserver.observe(document.body, { childList: true, subtree: true })
    }

    unmounted() {
        this.documentObserver?.disconnect()
        this.shadowObserver?.disconnect()
    }
}

export default toNative(InspectorButton)
</script>

<template>
  <button
    v-if="enabled"
    type="button"
    :title="$t('打开 Copilot 调试面板')"
    :aria-label="$t('打开 Copilot 调试面板')"
    class="btn-icon-sm"
    @click="openInspector"
  >
    <i class="fas fa-bug"></i>
  </button>
</template>
