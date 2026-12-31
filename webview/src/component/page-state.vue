<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

@Component
class PageState extends Vue {
    @Prop({ type: Boolean, default: false }) readonly loading!: boolean
    @Prop({ type: Boolean, default: false }) readonly failed!: boolean
    @Prop({ type: String, default: '' }) readonly icon!: string
    @Prop({ type: String, default: '' }) readonly title!: string
    @Prop({ type: String, default: '' }) readonly description!: string
    // 传入后显示「重试」按钮
    @Prop({ type: Function, default: undefined }) readonly retry?: () => unknown
    // 用于弹窗等已有内边距的容器，不再套用 .card-body
    @Prop({ type: Boolean, default: false }) readonly embedded!: boolean

    // 失败与空状态的图标样式
    get iconClass() {
        if (this.failed) {
            return 'fas fa-triangle-exclamation text-amber-500'
        }
        return [this.icon.includes(' ') ? this.icon : `fas ${this.icon}`, 'text-slate-300']
    }
}

export default toNative(PageState)
</script>

<template>
  <div :class="{ 'card-body': !embedded }">
    <div class="empty-state" :role="failed ? 'status' : undefined">
      <template v-if="loading">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </template>
      <template v-else>
        <div v-if="failed || icon" class="empty-state-icon">
          <i class="text-4xl" :class="iconClass" aria-hidden="true"></i>
        </div>
        <p class="empty-state-title">{{ title || (failed ? $t('加载失败') : '') }}</p>
        <slot>
          <p v-if="description" class="empty-state-description">{{ description }}</p>
        </slot>
        <button v-if="retry" type="button" class="btn btn-secondary mt-3" @click="retry()">
          <i class="fas fa-rotate" aria-hidden="true"></i>{{ $t('重试') }}
        </button>
      </template>
    </div>
  </div>
</template>
