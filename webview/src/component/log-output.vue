<script lang="ts">
import { Component, Prop, Ref, Vue, Watch, toNative } from 'vue-facing-decorator'

import type { LogStream } from '@/helper/log'

@Component
class LogOutput extends Vue {
    @Prop({ type: Object, required: true }) readonly logs!: LogStream
    @Ref readonly outputRef?: HTMLPreElement

    private followFrame: number | null = null
    private lastFollowTop: number | null = null

    @Watch('logs.content')
    onContentChange(content: string, previous: string) {
        if (!this.logs.active || !content || this.followFrame !== null) {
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
            if (this.logs.active && panel && panel.scrollTop >= top) {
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
  <div v-if="logs.loading" class="card-body">
    <div class="empty-state">
      <div class="spinner-lg"></div>
      <p class="text-slate-500">{{ $t('加载中...') }}</p>
    </div>
  </div>
  <pre v-else-if="logs.content || logs.active" ref="outputRef" tabindex="0" class="terminal-surface log-output m-4">{{ logs.content || $t('等待日志输出...') }}</pre>
  <div v-else class="card-body">
    <div class="empty-state">
      <div class="empty-state-icon">
        <i class="fas fa-file-lines text-2xl text-slate-300"></i>
      </div>
      <p class="text-slate-500 text-sm">{{ $t('暂无日志') }}</p>
    </div>
  </div>
</template>
