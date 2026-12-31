<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CaddyAutomaticHTTPS, CaddyServerCreate, CaddyServerDetail, CaddyServerUpdate } from '@/service/types'

import BaseModal from '@/component/modal.vue'
import OptionMultiSelect from '@/component/option-multi-select.vue'
import ToggleCard from '@/component/toggle-card.vue'

// 可选的 HTTP 协议
const protocolOptions = [
    { value: 'h1', label: 'H1' },
    { value: 'h2', label: 'H2' },
    { value: 'h2c', label: 'H2C' },
    { value: 'h3', label: 'H3' }
]

type StrictSNIHostMode = 'auto' | 'enabled' | 'disabled'

// 返回新建服务的表单初始值。
const defaultFormData = () => ({
    name: '',
    listen: '',
    protocols: ['h1', 'h2', 'h3'] as string[],
    idleTimeout: '',
    readTimeout: '',
    writeTimeout: '',
    maxHeaderBytes: 0,
    trustedProxyRanges: '',
    trustedProxiesStrict: true,
    trustedProxiesCustom: false,
    strictSNIHost: 'auto' as StrictSNIHostMode,
    autoHTTPSDisabled: false,
    redirectsDisabled: false
})

@Component({
    expose: ['show'],
    components: { BaseModal, OptionMultiSelect, ToggleCard },
    emits: ['success']
})
class ServerEditModal extends Vue {
    portal = usePortal()

    isOpen = false
    modalLoading = false
    editingID = ''
    originalConfig: Partial<CaddyServerUpdate> = {}
    formData = defaultFormData()

    readonly protocolOptions = protocolOptions

    // 是否为编辑模式
    get isEditMode() {
        return Boolean(this.editingID)
    }

    // 打开服务弹窗，未传服务时为新建。
    show(server: CaddyServerDetail | null) {
        this.formData = defaultFormData()
        this.editingID = server?.id || ''
        this.originalConfig = server ? this.serverConfig(server) : {}
        if (server) {
            this.formData.name = server.name
            this.formData.listen = (server.listen || []).join('\n')
            this.formData.protocols = server.protocols ? [...server.protocols] : []
            this.formData.idleTimeout = server.idle_timeout || ''
            this.formData.readTimeout = server.read_timeout || ''
            this.formData.writeTimeout = server.write_timeout || ''
            this.formData.maxHeaderBytes = server.max_header_bytes || 0
            this.formData.trustedProxyRanges = (server.trusted_proxies?.ranges || []).join('\n')
            this.formData.trustedProxiesStrict = server.trusted_proxies ? (server.trusted_proxies_strict || 0) > 0 : true
            this.formData.trustedProxiesCustom = Boolean(server.trustedProxiesCustom)
            this.formData.strictSNIHost = server.strict_sni_host === undefined
                ? 'auto'
                : (server.strict_sni_host ? 'enabled' : 'disabled')
            this.formData.autoHTTPSDisabled = server.automatic_https?.disable || false
            this.formData.redirectsDisabled = server.automatic_https?.disable_redirects || false
        }
        this.isOpen = true
    }

    // 去除只读字段，得到可提交的服务配置
    serverConfig(server: CaddyServerDetail): CaddyServerUpdate {
        return Object.fromEntries(Object.entries(server).filter(([key]) => !['id', 'name', 'routeCount', 'trustedProxiesCustom'].includes(key))) as CaddyServerUpdate
    }

    // 校验表单并构造请求，保留原配置中表单未覆盖的字段。
    buildPayload(): CaddyServerUpdate | null {
        if (!this.formData.name) {
            this.portal.showNotification('error', this.$t('请输入服务名称'))
            return null
        }
        const listen = this.formData.listen.split(/[\s,]+/).map(item => item.trim()).filter(Boolean)
        if (!listen.length) {
            this.portal.showNotification('error', this.$t('请至少填写一个监听地址'))
            return null
        }
        const protocols = [...this.formData.protocols]
        if ((protocols.includes('h2') || protocols.includes('h2c')) && !protocols.includes('h1')) {
            this.portal.showNotification('error', this.$t('启用 H2 或 H2C 时必须同时启用 H1'))
            return null
        }

        let automaticHTTPS: CaddyAutomaticHTTPS | undefined
        if (this.originalConfig.automatic_https || this.formData.autoHTTPSDisabled || this.formData.redirectsDisabled) {
            automaticHTTPS = {
                disable: this.formData.autoHTTPSDisabled,
                disable_redirects: this.formData.redirectsDisabled
            }
        }

        const payload: CaddyServerUpdate = {
            ...this.originalConfig,
            listen,
            protocols,
            idle_timeout: this.formData.idleTimeout.trim() || undefined,
            read_timeout: this.formData.readTimeout.trim() || undefined,
            write_timeout: this.formData.writeTimeout.trim() || undefined,
            max_header_bytes: this.formData.maxHeaderBytes || undefined,
            automatic_https: automaticHTTPS
        }
        if (this.formData.trustedProxiesCustom) {
            delete payload.trusted_proxies
            delete payload.trusted_proxies_strict
        } else {
            const ranges = this.formData.trustedProxyRanges.split(/[\s,]+/).filter(Boolean)
            if (ranges.length) {
                payload.trusted_proxies = { source: 'static', ranges }
                payload.trusted_proxies_strict = this.formData.trustedProxiesStrict ? Math.max(this.originalConfig.trusted_proxies_strict || 0, 1) : 0
            } else {
                delete payload.trusted_proxies
                delete payload.trusted_proxies_strict
            }
        }
        if (this.formData.strictSNIHost === 'auto') {
            delete payload.strict_sni_host
        } else {
            payload.strict_sni_host = this.formData.strictSNIHost === 'enabled'
        }
        return payload
    }

    // 创建或更新服务。
    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        const config = this.buildPayload()
        if (!config) {
            return
        }

        this.modalLoading = true
        try {
            if (this.isEditMode) {
                await api.caddyServerUpdate(this.editingID, config)
                this.portal.showNotification('success', this.$t('服务更新成功'))
            } else {
                const data: CaddyServerCreate = { name: this.formData.name, ...config }
                await api.caddyServerCreate(data)
                this.portal.showNotification('success', this.$t('服务创建成功'))
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(ServerEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="isEditMode ? $t('编辑服务') : $t('新建服务')" :loading="modalLoading" confirm-class="btn-rose" @confirm="handleConfirm">
    <div class="space-y-4">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('服务名称') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.name" class="input font-mono" :disabled="isEditMode" :placeholder="$t('请输入服务名称')" />
        </label>
        <p class="form-help">{{ $t('例如 srv0；名称创建后不可修改，并会原样保留') }}</p>
      </div>

      <div>
        <label class="block">
          <span class="form-label">{{ $t('监听地址') }} <span class="text-red-500">*</span></span>
          <textarea v-model="formData.listen" rows="3" class="input font-mono text-sm" placeholder=":80&#10;:443"></textarea>
        </label>
        <p class="form-help">{{ $t('每行一个地址，例如 :80、:443 或 127.0.0.1:8080') }}</p>
      </div>

      <div>
        <label class="form-label">{{ $t('协议') }}</label>
        <OptionMultiSelect
          v-model="formData.protocols"
          :options="protocolOptions"
          aria-label="服务协议"
          placeholder="请选择服务协议"
          search-placeholder="搜索协议"
          empty-text="未找到匹配协议"
        />
        <p class="form-help">{{ $t('支持多选；未选择时使用 Caddy 默认协议。H2 与 H2C 依赖 H1') }}</p>
      </div>

      <hr class="form-divider" />

      <div class="space-y-4">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('可信代理 IP / CIDR') }}</span>
            <textarea v-model="formData.trustedProxyRanges" rows="3" class="input font-mono text-sm" :disabled="formData.trustedProxiesCustom"></textarea>
          </label>
          <p class="form-help">
            {{ $t('仅填写实际反向代理的 IP 或网段，每行一个；留空表示不信任代理转发的客户端 IP。') }}
            {{ $t('例如：') }}<code class="block whitespace-pre-line">192.0.2.10&#10;10.0.0.0/8&#10;2001:db8::/32</code>
          </p>
        </div>
        <ToggleCard
          v-model="formData.trustedProxiesStrict"
          :disabled="formData.trustedProxiesCustom || !formData.trustedProxyRanges.trim()"
          :label="$t('严格解析代理请求头')"
          :desc="$t('从右向左解析 X-Forwarded-For，推荐与可信代理列表一起启用，防止伪造客户端 IP')"
        />
        <p v-if="formData.trustedProxiesCustom" class="modal-warning">{{ $t('此服务使用自定义可信代理来源，请在原始配置中维护；保存其他选项不会覆盖它') }}</p>
      </div>

      <div class="form-grid md:grid-cols-3">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('空闲超时') }}</span>
            <input v-model="formData.idleTimeout" class="input" />
          </label>
          <p class="form-help">{{ $t('时间格式，例如 {0}；留空使用 Caddy 默认值', '5m') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('读取超时') }}</span>
            <input v-model="formData.readTimeout" class="input" />
          </label>
          <p class="form-help">{{ $t('时间格式，例如 {0}；留空使用 Caddy 默认值', '30s') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('写入超时') }}</span>
            <input v-model="formData.writeTimeout" class="input" />
          </label>
          <p class="form-help">{{ $t('时间格式，例如 {0}；留空使用 Caddy 默认值', '30s') }}</p>
        </div>
      </div>

      <div>
        <label class="block">
          <span class="form-label">{{ $t('最大请求头字节数') }}</span>
          <input v-model.number="formData.maxHeaderBytes" type="number" min="0" class="input" />
        </label>
        <p class="form-help">{{ $t('0 表示使用默认值') }}</p>
      </div>

      <hr class="form-divider" />

      <div class="space-y-4">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('严格校验 SNI Host') }}</span>
            <select v-model="formData.strictSNIHost" class="input">
              <option value="auto">{{ $t('跟随 Caddy 默认规则') }}</option>
              <option value="enabled">{{ $t('启用') }}</option>
              <option value="disabled">{{ $t('禁用') }}</option>
            </select>
          </label>
          <p class="form-help">{{ $t('默认规则会在配置 TLS 客户端认证时自动启用严格校验') }}</p>
        </div>
        <ToggleCard v-model="formData.autoHTTPSDisabled" :label="$t('禁用自动 HTTPS')" :desc="$t('关闭该服务的自动证书和 HTTPS 配置')" />
        <ToggleCard v-model="formData.redirectsDisabled" :label="$t('禁用 HTTPS 重定向')" :desc="$t('保留自动 HTTPS，但不将 HTTP 请求重定向到 HTTPS')" />
      </div>
    </div>

    <template #confirm-text>{{ isEditMode ? $t('保存') : $t('新建') }}</template>
  </BaseModal>
</template>
