<script lang="ts">
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

@Component
class LogOutput extends Vue {
    @Prop({ type: String, required: true }) readonly content!: string
    @Prop({ type: Boolean, required: true }) readonly active!: boolean
    @Prop({ type: Boolean, required: true }) readonly truncated!: boolean
    @Ref readonly outputRef?: HTMLPreElement

    private followFrame: number | null = null
    private lastFollowTop: number | null = null

    @Watch('content')
    onContentChange(content: string, previous: string) {
        if (!content || this.followFrame !== null) {
            return
        }

        // 换行或视口变矮会增大距底部的距离，仍在上次追尾位置时继续跟随。
        const output = this.outputRef
        const top = output?.scrollTop ?? 0
        if (previous && output && top !== this.lastFollowTop && output.scrollHeight - output.clientHeight - top >= 100) {
            this.lastFollowTop = null
            return
        }
        // 同一帧内只追尾一次，等待期间用户上翻则让出滚动控制。
        this.followFrame = requestAnimationFrame(() => {
            this.followFrame = null
            const panel = this.outputRef
            if (panel && panel.scrollTop >= top) {
                panel.scrollTop = panel.scrollHeight
                this.lastFollowTop = panel.scrollTop
            }
        })
    }

    beforeUnmount() {
        if (this.followFrame !== null) {
            cancelAnimationFrame(this.followFrame)
        }
    }
}

export default toNative(LogOutput)
</script>

<template>
  <p class="mx-4 shrink-0" role="status">
    <span v-if="truncated" class="badge badge-warning mt-4">{{ $t('日志过长，仅显示最新内容') }}</span>
  </p>
  <pre v-if="content || active" ref="outputRef" tabindex="0" class="terminal-surface log-output m-4">{{ content || $t('等待日志输出...') }}</pre>
  <div v-else class="card-body">
    <div class="empty-state">
      <div class="empty-state-icon">
        <i class="fas fa-file-lines text-2xl text-slate-300"></i>
      </div>
      <p class="text-slate-500 text-sm">{{ $t('暂无日志') }}</p>
    </div>
  </div>
</template>
