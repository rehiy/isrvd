<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { useConfigStore, usePortal } from '@/stores'

import IconSelect from '@/component/icon-select.vue'

@Component({ components: { IconSelect } })
class ConfigIntegrations extends Vue {
    portal = usePortal()
    config = useConfigStore()

    get iconDisabled() {
        return !this.portal.hasPerm('PUT /api/system/config') || this.config.saving || this.config.loading
    }

    addLink() {
        this.config.draft.links.push({ label: '', url: '', icon: 'fas fa-link' })
    }

    removeLink(index: number) {
        this.config.draft.links.splice(index, 1)
    }
}

export default toNative(ConfigIntegrations)
</script>

<template>
  <div class="max-w-4xl space-y-6">
    <!-- AI 助手 -->
    <section v-if="!portal.currentNodeId" class="space-y-4">
      <div class="config-section-heading">
        <div>
          <h2 class="config-section-title">{{ $t('AI 助手') }}</h2>
          <p class="config-section-description">{{ $t('LLM 代理与模型改写') }}</p>
        </div>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('模型名称') }}</span>
          <input v-model="config.draft.copilot.model" type="text" :placeholder="$t('请输入模型名称')" class="input" />
        </label>
        <p class="form-help">{{ $t('代理转发时强制改写请求体中的 model 字段，留空则不改写') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('基础地址') }}</span>
          <input v-model="config.draft.copilot.baseUrl" type="text" :placeholder="$t('请输入基础地址')" class="input" />
        </label>
        <p class="form-help">{{ $t('示例：https://api.openai.com/v1；OpenAI 兼容的 LLM API 基础地址，留空则禁用代理') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('API 密钥') }}</span>
          <input v-model="config.draft.copilot.apiKey" type="password" :placeholder="$t('留空则保持不变')" class="input" autocomplete="new-password" />
        </label>
        <p class="form-help">{{ $t('代理转发时以 Bearer 形式注入 Authorization 请求头') }}</p>
      </div>
    </section>

    <!-- 应用市场 -->
    <section class="space-y-4">
      <div class="config-section-heading">
        <div>
          <h2 class="config-section-title">{{ $t('应用市场') }}</h2>
          <p class="config-section-description">{{ $t('市场 iframe 站点地址') }}</p>
        </div>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('站点 URL') }}</span>
          <input v-model="config.draft.marketplace.url" type="text" :placeholder="$t('请输入应用市场 URL')" class="input" />
        </label>
        <p class="form-help">{{ $t('应用市场页面以 iframe 方式嵌入，并通过 postMessage 协议接收安装事件') }}</p>
      </div>
    </section>

    <!-- 导航链接 -->
    <section class="space-y-4">
      <div class="config-section-heading">
        <div>
          <h2 class="config-section-title">{{ $t('导航链接') }}</h2>
          <p class="config-section-description">{{ $t('顶部工具栏外部链接') }}</p>
        </div>
      </div>
      <div v-if="config.draft.links.length === 0" class="empty-note">{{ $t('暂无链接，点击下方按钮添加') }}</div>
      <div v-else class="space-y-4">
        <div v-for="(link, index) in config.draft.links" :key="index" class="panel-frame">
          <div class="card-body space-y-4">
            <div class="flex items-center justify-between">
              <span class="config-section-title">{{ $t('链接') }} {{ index + 1 }}</span>
              <button type="button" class="btn-icon btn-icon-red" :title="$t('删除链接')" @click="removeLink(index)">
                <i class="fas fa-trash text-xs"></i>
              </button>
            </div>
            <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
              <div>
                <label class="block">
                  <span class="form-label">{{ $t('名称') }}</span>
                  <input v-model="link.label" type="text" required :placeholder="$t('如：工具箱')" class="input" />
                </label>
              </div>
              <div>
                <label class="block">
                  <span class="form-label">{{ $t('链接地址') }}</span>
                  <input v-model="link.url" type="url" required pattern="https?://.*" placeholder="https://example.com" class="input" />
                </label>
              </div>
              <div>
                <label :for="`config-link-icon-${index + 1}`" class="form-label">{{ $t('图标') }}</label>
                <IconSelect :id="`config-link-icon-${index + 1}`" v-model="link.icon" :disabled="iconDisabled" />
              </div>
            </div>
          </div>
        </div>
      </div>
      <button type="button" class="btn-add-row" @click="addLink">
        <i class="fas fa-plus text-xs"></i>{{ $t('添加链接') }}
      </button>
    </section>
  </div>
</template>
