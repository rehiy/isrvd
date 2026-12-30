<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { copyToClipboard } from '@/helper/dom'

@Component
class AccountTokens extends Vue {
    portal = usePortal()

    tokenForm = { name: '', expiresIn: 86400 }
    tokenLoading = false
    newToken = ''

    expiryOptions = [
        { label: '1 小时', value: 3600 },
        { label: '24 小时', value: 86400 },
        { label: '7 天', value: 604800 },
        { label: '30 天', value: 2592000 },
        { label: '90 天', value: 7776000 },
        { label: '365 天', value: 31536000 }
    ]

    get canCreateToken() {
        return this.portal.hasPerm('POST /api/account/token')
    }

    async handleCreateToken() {
        if (this.tokenLoading) {
            return
        }
        const name = this.tokenForm.name.trim()
        if (!name) {
            this.portal.showNotification('error', this.$t('请输入令牌名称'))
            return
        }
        this.tokenLoading = true
        try {
            const { payload } = await api.accountTokenCreate({ name, expiresIn: this.tokenForm.expiresIn })
            this.newToken = payload?.token ?? ''
            this.tokenForm.name = ''
            this.portal.showNotification('success', this.$t('令牌创建成功'))
        } finally {
            this.tokenLoading = false
        }
    }

    async copyToken(token: string) {
        const ok = await copyToClipboard(token)
        this.portal.showNotification(ok ? 'success' : 'error', ok ? this.$t('令牌已复制到剪贴板') : this.$t('复制失败，请手动复制'))
    }
}

export default toNative(AccountTokens)
</script>

<template>
  <div class="page">
    <div class="page-toolbar flex items-center justify-between gap-3">
      <div class="title-group">
        <div class="page-icon bg-indigo-500">
          <i class="fas fa-key text-white" aria-hidden="true"></i>
        </div>
        <div class="min-w-0">
          <h1 class="title-text">{{ $t('API 令牌') }}</h1>
          <p class="title-subtitle hidden md:flex">{{ $t('创建用于自动化调用的账号令牌') }}</p>
          <p class="title-subtitle-truncate block md:hidden">{{ $t('自动化调用令牌') }}</p>
        </div>
      </div>
      <template v-if="canCreateToken">
        <button
          v-if="newToken"
          type="button"
          class="btn btn-secondary shrink-0 whitespace-nowrap max-md:w-9 max-md:px-0"
          :title="$t('复制令牌')"
          @click="copyToken(newToken)"
        >
          <i class="fas fa-copy" aria-hidden="true"></i>
          <span class="max-md:sr-only">{{ $t('复制令牌') }}</span>
        </button>
        <button
          v-else
          type="submit"
          form="apikey-form"
          :disabled="tokenLoading || !tokenForm.name.trim()"
          :aria-busy="tokenLoading"
          class="btn btn-indigo shrink-0 whitespace-nowrap max-md:w-9 max-md:px-0"
          :title="$t('生成令牌')"
        >
          <i :class="tokenLoading ? 'fas fa-spinner fa-spin' : 'fas fa-plus'" aria-hidden="true"></i>
          <span class="max-md:sr-only">{{ $t('生成令牌') }}</span>
        </button>
      </template>
    </div>

    <div v-if="canCreateToken" class="card-body">
      <div class="max-w-4xl space-y-6">
        <section class="space-y-4">
          <div class="config-section-heading">
            <h2 class="config-section-title">{{ $t('生成令牌') }}</h2>
            <p class="config-section-description">{{ $t('为自动化任务设置令牌名称和有效期') }}</p>
          </div>
          <form id="apikey-form" class="space-y-4" @submit.prevent="handleCreateToken">
            <label class="block">
              <span class="form-label">{{ $t('令牌名称') }}</span>
              <input v-model="tokenForm.name" type="text" class="input" :placeholder="$t('请输入令牌名称')" maxlength="64" />
            </label>
            <label class="block">
              <span class="form-label">{{ $t('有效期') }}</span>
              <select v-model="tokenForm.expiresIn" class="input">
                <option v-for="opt in expiryOptions" :key="opt.value" :value="opt.value">{{ $t(opt.label) }}</option>
              </select>
            </label>
          </form>

          <div v-if="newToken" class="space-y-2">
            <div class="flex items-center justify-between gap-3">
              <h3 class="section-title">{{ $t('生成结果') }}</h3>
              <button
                type="button"
                class="btn-icon-sm shrink-0"
                :title="$t('关闭')"
                :aria-label="$t('关闭')"
                @click="newToken = ''"
              >
                <i class="fas fa-times text-sm" aria-hidden="true"></i>
              </button>
            </div>
            <code class="detail-value-mono max-h-32 overflow-auto">{{ newToken }}</code>
          </div>

          <ul class="list-disc space-y-1 pl-5 text-xs text-slate-500">
            <li>{{ $t('创建后仅显示一次，请立即复制保存') }}</li>
            <li>{{ $t('妥善保存令牌，不要将其写入代码或日志') }}</li>
            <li>{{ $t('修改密码后，已签发的 API 令牌 自动失效') }}</li>
            <li>{{ $t('按任务选择最短可用有效期') }}</li>
          </ul>
        </section>

        <section class="space-y-4">
          <div class="config-section-heading">
            <h2 class="config-section-title">{{ $t('调用方式') }}</h2>
            <p class="config-section-description">{{ $t('在 Authorization 请求头中传入令牌') }}</p>
          </div>
          <div>
            <pre class="detail-value-mono overflow-x-auto whitespace-pre"><code v-pre>curl \
  --header 'Authorization: Bearer YOUR_API_TOKEN' \
  'https://isrvd.example.com/api/overview/version?current=1'</code></pre>
            <p class="form-help">{{ $t('请替换示例中的服务地址和令牌；查询版本需要相应的接口权限') }}</p>
          </div>
        </section>
      </div>
    </div>

    <div v-else class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-lock text-4xl text-slate-300"></i>
        </div>
        <p class="empty-state-title">{{ $t('无权限创建 API 令牌') }}</p>
        <p class="empty-state-description">{{ $t('请联系管理员调整账号权限') }}</p>
      </div>
    </div>
  </div>
</template>
