<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

@Component({ expose: [] })
class ToolProgress extends Vue {
    @Prop({ type: String, required: true }) readonly label!: string
    @Prop({ type: Object, default: undefined }) readonly args?: { path?: string; tag?: string; q?: string }
    @Prop({ type: String, default: 'inProgress' }) readonly status!: string
    @Prop({ type: null, default: undefined }) readonly result?: unknown

    // 工具正在处理的对象
    get target() {
        return this.args?.path || this.args?.tag || this.args?.q
    }

    // 工具返回的错误信息
    get error() {
        try {
            const result: unknown = typeof this.result === 'string' ? JSON.parse(this.result) : this.result
            if (!result || typeof result !== 'object' || !('success' in result) || result.success !== false) {
                return ''
            }
            return 'message' in result && typeof result.message === 'string' && result.message ? result.message : '请求失败'
        } catch {
            return ''
        }
    }
}

export default toNative(ToolProgress)
</script>

<template>
  <div class="py-1.5 text-xs text-slate-500">
    <div class="inline-info min-w-0">
      <i class="fas w-4 text-center flex-shrink-0" :class="error ? 'fa-circle-exclamation text-red-500' : status === 'complete' ? 'fa-check text-slate-400' : 'fa-circle-notch fa-spin'" aria-hidden="true"></i>
      <span class="flex-shrink-0">{{ $t(label) }}</span>
      <span v-if="target" class="truncate text-slate-400">{{ target }}</span>
    </div>
    <p v-if="error" class="mt-1 ml-6 text-red-500 break-words">{{ $t(error) }}</p>
  </div>
</template>
