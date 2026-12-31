<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { copyToClipboard } from '@/helper/dom'

import BaseModal from '@/component/modal.vue'

// 可选的安装方式
const installOptions = [
    { key: 'bare', label: '裸机安装', flag: '' },
    { key: 'docker', label: 'Docker 安装', flag: ' --docker' }
] as const

type InstallOption = typeof installOptions[number]

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class NodeCreateModal extends Vue {
    portal = usePortal()
    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    name = ''
    // token 仅在本次创建成功后展示。
    token = ''
    centerAddress = ''
    readonly installOptions = installOptions
    readonly commandPrefix = 'export ISRVD_MODE=agent\nexport ISRVD_CENTER_URL='
    copiedCommands: Partial<Record<InstallOption['key'], number>> = {}
    private copyRequestId = 0

    // ─── 计算属性 ───
    // 规范化后的中控地址，格式无效时为空
    get validCenterAddress() {
        const address = this.centerAddress.trim().replace(/\/+$/, '')
        if (!/^https?:\/\/[^/?#@\\\s]+$/i.test(address)) {
            return ''
        }
        try {
            return new URL(address).origin
        } catch {
            return ''
        }
    }

    // 地址变化后清除已复制标记
    @Watch('validCenterAddress')
    resetCopyFeedback() {
        this.copyRequestId++
        this.copiedCommands = {}
    }

    // 转义 Shell 参数
    shellQuote(value: string) {
        return "'" + value.replace(/'/g, "'\\''") + "'"
    }

    // 安装命令中设置令牌与执行脚本的部分
    commandSuffix(option: InstallOption) {
        return `\nexport ISRVD_NODE_TOKEN=${this.shellQuote(this.token)}\nbash <(curl -sL https://isrvd.rehiy.com/install/) install${option.flag}`
    }

    // ─── 方法 ───
    // 打开弹窗，默认使用当前访问地址
    show() {
        this.name = ''
        this.token = ''
        this.centerAddress = window.location.origin
        this.resetCopyFeedback()
        this.isOpen = true
    }

    // 创建节点并取得接入令牌
    async handleConfirm() {
        if (this.modalLoading || this.token || !this.name.trim()) {
            return
        }
        this.modalLoading = true
        try {
            const res = await api.nodeCreate({ name: this.name.trim() })
            this.token = res.payload?.token || ''
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }

    // 复制安装命令，期间地址或令牌变化则放弃。
    async copyCommand(option: InstallOption, event: MouseEvent) {
        const address = this.validCenterAddress
        const token = this.token
        if (!address || !token) {
            return
        }
        const requestId = ++this.copyRequestId
        const isCurrent = () => requestId === this.copyRequestId && this.isOpen && address === this.validCenterAddress && token === this.token
        const command = `${this.commandPrefix}${this.shellQuote(address)}${this.commandSuffix(option)}`
        const ok = await copyToClipboard(command, event.currentTarget, isCurrent)
        if (!isCurrent()) {
            return
        }
        if (!ok) {
            this.portal.showNotification('error', this.$t('复制失败，请手动复制'))
            return
        }
        this.copiedCommands[option.key] = requestId
        setTimeout(() => {
            if (this.copiedCommands[option.key] === requestId) {
                delete this.copiedCommands[option.key]
            }
        }, 2000)
    }
}

export default toNative(NodeCreateModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('接入节点')" :loading="modalLoading" :show-confirm="!token" :confirm-disabled="!name.trim()" :confirm-form="formId" confirm-class="btn-orange">
    <!-- 接入命令：仅在创建成功后展示 -->
    <div v-if="token" class="space-y-4">
      <div>
        <label class="block">
          <span class="form-label">ISRVD_CENTER_URL <span class="text-red-500">*</span></span>
          <input
            v-model="centerAddress"
            type="url"
            class="input"
            placeholder="https://center.example.com"
            :aria-describedby="validCenterAddress ? undefined : `${formId}-center-address-help`"
            :aria-invalid="!validCenterAddress"
            required
          />
        </label>
        <p v-if="!validCenterAddress" :id="`${formId}-center-address-help`" class="form-help">{{ $t('请输入受管机可访问的 HTTP(S) 中控地址，不含路径、查询参数、片段或账号密码') }}</p>
      </div>
      <div class="space-y-3">
        <section v-for="option in installOptions" :key="option.key" :aria-labelledby="`${formId}-${option.key}`" class="space-y-1">
          <div class="flex items-center justify-between gap-3">
            <h2 :id="`${formId}-${option.key}`" class="config-section-title">{{ $t(option.label) }}</h2>
            <button
              type="button"
              class="btn-icon-sm shrink-0 bg-slate-50 enabled:not-data-success:text-slate-600"
              :disabled="!validCenterAddress"
              :data-success="copiedCommands[option.key] ? '' : undefined"
              :aria-label="`${$t('复制命令')} · ${$t(option.label)}`"
              :title="copiedCommands[option.key] ? $t('已复制') : $t('复制命令')"
              @click="copyCommand(option, $event)"
            >
              <i :class="copiedCommands[option.key] ? 'fas fa-check' : 'fas fa-copy'" class="text-xs" aria-hidden="true"></i>
            </button>
          </div>
          <span class="sr-only" role="status">{{ copiedCommands[option.key] ? `${$t(option.label)} · ${$t('已复制')}` : '' }}</span>
          <pre class="terminal-surface text-emerald-400 rounded-xl p-4 text-xs font-mono overflow-x-auto whitespace-pre-wrap break-all">{{ commandPrefix }}<template v-if="validCenterAddress">{{ shellQuote(validCenterAddress) }}</template><strong v-else class="text-amber-300 underline underline-offset-2">&lt;center-url&gt;</strong>{{ commandSuffix(option) }}</pre>
        </section>
      </div>
    </div>

    <!-- 创建表单 -->
    <form v-else :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('备注') }} <span class="text-red-500">*</span></span>
          <input v-model="name" type="text" maxlength="64" required class="input" />
        </label>
        <p class="form-help">{{ $t('如：杭州机房 web-01') }}</p>
      </div>
    </form>

    <template v-if="token" #footer-note>
      {{ $t('token 仅在创建时显示，请妥善保存；长期有效，仅允许一个客户端在线') }}
    </template>
    <template #confirm-text>{{ $t('生成令牌') }}</template>
  </BaseModal>
</template>
