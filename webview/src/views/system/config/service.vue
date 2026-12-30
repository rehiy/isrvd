<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { useConfigStore, usePortal } from '@/stores'

import ToggleCard from '@/component/toggle-card.vue'

@Component({ components: { ToggleCard } })
class ConfigService extends Vue {
    portal = usePortal()
    config = useConfigStore()
}

export default toNative(ConfigService)
</script>

<template>
  <div class="max-w-4xl space-y-6">
    <section class="space-y-4">
      <div class="config-section-heading">
        <h2 class="config-section-title">{{ $t('基础服务') }}</h2>
        <p class="config-section-description">{{ $t('页面标题、监听地址、目录、上传与跨域') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('浏览器标签页标题') }}</span>
          <input v-model="config.draft.server.title" type="text" :placeholder="$t('例如：内网机器、外部机器')" class="input" />
        </label>
        <p class="form-help">{{ $t('仅登录后显示，并自动追加当前页面名称；留空使用 iSrvd') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('监听地址') }}</span>
          <input v-model="config.draft.server.listenAddr" type="text" :placeholder="$t('请输入监听地址')" class="input" />
        </label>
        <p class="form-help">{{ $t('HTTP 服务监听地址，如 :8080 或 127.0.0.1:8080（重启生效）') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('基础目录') }}</span>
          <input :value="config.draft.server.rootDirectory" type="text" class="input" readonly />
        </label>
        <p class="form-help">{{ $t('基础目录在控制台中只读，如需更改请修改部署配置并重启服务') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('文件上传大小限制（字节）') }}</span>
          <input v-model.number="config.draft.server.maxUploadSize" type="number" min="0" :placeholder="$t('请输入文件上传大小限制')" class="input" />
        </label>
        <p class="form-help">{{ $t('单次上传的最大文件大小，默认 104857600（100 MB）') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('允许的跨域 Origin') }}</span>
          <textarea v-model="config.allowedOriginsText" rows="3" :placeholder="$t('请输入，每行一个')" class="input font-mono text-xs"></textarea>
        </label>
        <p class="form-help">{{ $t('示例：https://example.com、https://*.example.com；支持通配符 *；留空则不限制') }}</p>
      </div>
    </section>

    <section v-if="!portal.currentNodeId" class="space-y-4">
      <div class="config-section-heading">
        <h2 class="config-section-title">{{ $t('JWT 令牌') }}</h2>
        <p class="config-section-description">{{ $t('令牌签名密钥与登录令牌有效期') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('JWT 签名密钥') }}</span>
          <input v-model="config.draft.server.jwtSecret" type="password" :placeholder="$t('留空则保持不变')" class="input" autocomplete="new-password" />
        </label>
        <p class="form-help">{{ $t('登录令牌和 API 令牌共用此密钥，修改后已签发的令牌将失效') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('登录令牌有效期（秒）') }}</span>
          <input v-model.number="config.draft.server.jwtExpiration" type="number" min="60" :placeholder="$t('请输入登录令牌有效期')" class="input" />
        </label>
        <p class="form-help">{{ $t('默认 86400 秒（24 小时）；API 令牌有效期在创建时单独设置') }}</p>
      </div>
    </section>

    <section class="space-y-4">
      <div class="config-section-heading">
        <h2 class="config-section-title">{{ $t('高级开关') }}</h2>
        <p class="config-section-description">{{ $t('按需启用开发与调试功能') }}</p>
      </div>
      <ToggleCard v-if="!portal.currentNodeId" v-model="config.draft.server.openapi" :label="$t('API 文档')" :desc="$t('开启后对外提供 /openapi/ 接口文档页（含全部接口结构，建议生产环境关闭）')" />
      <ToggleCard v-model="config.draft.server.debug" :label="$t('Debug 模式')" :desc="$t('开启后输出详细调试日志')" />
    </section>
  </div>
</template>
