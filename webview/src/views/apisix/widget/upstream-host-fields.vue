<script lang="ts">
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import type { ApisixUpstreamPassHost } from '@/service/types'

@Component({
    expose: ['focusHost'],
    emits: ['update:passHost', 'update:upstreamHost']
})
class UpstreamHostFields extends Vue {
    @Prop({ required: true }) passHost!: ApisixUpstreamPassHost
    @Prop({ required: true }) upstreamHost!: string
    @Prop({ type: Boolean, default: false }) splitOnRewrite!: boolean
    @Ref readonly hostRef!: HTMLInputElement

    // Host 传递方式
    get mode() { return this.passHost }
    set mode(value: ApisixUpstreamPassHost) { this.$emit('update:passHost', value) }

    // 指定的上游 Host
    get host() { return this.upstreamHost }
    set host(value: string) { this.$emit('update:upstreamHost', value) }

    // 聚焦 Host 输入框
    focusHost() {
        this.hostRef?.focus()
    }
}

export default toNative(UpstreamHostFields)
</script>

<template>
  <div :class="splitOnRewrite && mode === 'rewrite' ? 'form-grid form-grid-sm' : 'space-y-4'">
    <div>
      <label class="block">
        <span class="form-label">{{ $t('Host 传递方式') }}</span>
        <select v-model="mode" class="input">
          <option value="pass">{{ $t('透传客户端 Host（默认）') }}</option>
          <option value="node">{{ $t('使用节点 Host') }}</option>
          <option value="rewrite">{{ $t('指定上游 Host') }}</option>
        </select>
      </label>
      <p class="form-help">{{ $t('控制转发到后端的 Host 请求头，与路由的 Host 匹配条件无关') }}</p>
    </div>
    <div v-if="mode === 'rewrite'">
      <label class="block">
        <span class="form-label">{{ $t('上游 Host') }} <span class="text-red-500">*</span></span>
        <input ref="hostRef" v-model="host" type="text" class="input" :placeholder="$t('例如：backend.example.com')" />
      </label>
    </div>
  </div>
</template>
