<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

@Component
class DetailToolbar extends Vue {
    @Prop({ type: String, required: true }) readonly icon!: string
    @Prop({ type: String, required: true }) readonly iconClass!: string
    @Prop({ type: String, required: true }) readonly title!: string
    @Prop({ type: String, default: '' }) readonly subtitle!: string
    @Prop({ type: Boolean, default: false }) readonly loading!: boolean
    // 传入后显示刷新按钮
    @Prop({ type: Function, default: undefined }) readonly refresh?: () => unknown
}

export default toNative(DetailToolbar)
</script>

<template>
  <div class="page-toolbar">
    <!-- 桌面端 -->
    <div class="toolbar-desktop gap-3">
      <div class="title-group flex-1">
        <div class="page-icon" :class="iconClass">
          <i class="fas text-white" :class="icon" aria-hidden="true"></i>
        </div>
        <div class="min-w-0">
          <h1 class="title-text">{{ title }}</h1>
          <p class="title-subtitle-truncate font-mono">{{ subtitle }}</p>
        </div>
      </div>
      <div class="action-group">
        <slot name="tabs"></slot>
        <slot name="actions" :mobile="false"></slot>
        <button v-if="refresh" type="button" class="btn btn-secondary" :disabled="loading" :aria-busy="loading" @click="refresh()">
          <i class="fas" :class="loading ? 'fa-spinner fa-spin' : 'fa-rotate'" aria-hidden="true"></i>{{ $t('刷新') }}
        </button>
      </div>
    </div>
    <!-- 移动端 -->
    <div class="block md:hidden">
      <div class="flex items-center justify-between gap-3">
        <div class="title-group flex-1">
          <div class="page-icon" :class="iconClass">
            <i class="fas text-white" :class="icon" aria-hidden="true"></i>
          </div>
          <div class="min-w-0">
            <h1 class="title-text">{{ title }}</h1>
            <p class="title-subtitle-truncate font-mono">{{ subtitle }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <slot name="actions" :mobile="true"></slot>
          <button v-if="refresh" type="button" class="btn btn-secondary btn-square" :title="$t('刷新')" :disabled="loading" :aria-busy="loading" @click="refresh()">
            <i class="fas text-sm" :class="loading ? 'fa-spinner fa-spin' : 'fa-rotate'" aria-hidden="true"></i>
          </button>
        </div>
      </div>
      <div v-if="$slots.tabs" class="mt-3">
        <slot name="tabs"></slot>
      </div>
    </div>
  </div>
</template>
