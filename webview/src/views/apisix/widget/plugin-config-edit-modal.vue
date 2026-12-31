<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type {
    ApisixPluginConfig,
    ApisixPluginConfigUpsert,
    ApisixRoute
} from '@/service/types'

import BaseModal from '@/component/modal.vue'

import PluginConfigPanel from './plugin-config-panel.vue'

// 表单初始值
const defaultFormData = () => ({
    id: '',
    desc: '',
    plugins: {} as Record<string, unknown>
})

@Component({
    expose: ['show'],
    components: { BaseModal, PluginConfigPanel },
    emits: ['success']
})
class PluginConfigEditModal extends Vue {
    portal = usePortal()

    declare $refs: { pluginPanel: InstanceType<typeof PluginConfigPanel> }

    isOpen = false
    modalLoading = false
    isEditMode = false
    formData = defaultFormData()
    availablePlugins: Record<string, { schema: Record<string, unknown> }> = {}
    routes: ApisixRoute[] = []

    private resourceVersion = 0

    // 恢复表单初始值
    resetForm() {
        this.formData = defaultFormData()
    }

    // 打开插件配置弹窗，未传配置时为新建。
    show(config: ApisixPluginConfig | null = null) {
        if (this.modalLoading || this.isOpen) {
            return
        }
        if (config) {
            this.isEditMode = true
            this.formData = {
                id: config.id || '',
                desc: config.desc || '',
                plugins: { ...(config.plugins || {}) }
            }
        } else {
            this.isEditMode = false
            this.resetForm()
        }
        this.isOpen = true
        this.availablePlugins = {}
        this.routes = []
        const version = ++this.resourceVersion
        const isCurrent = () => this.isOpen && version === this.resourceVersion
        if (this.portal.hasPerm('GET /api/apisix/plugins')) {
            void api.apisixPluginList().then(({ payload }) => {
                if (isCurrent()) {
                    this.availablePlugins = payload ?? {}
                }
            }).catch(() => {})
        }
        if (this.portal.hasPerm('GET /api/apisix/routes') && this.portal.hasPerm('GET /api/apisix/route/:id')) {
            void api.apisixRouteList().then(({ payload }) => {
                if (isCurrent()) {
                    this.routes = payload ?? []
                }
            }).catch(() => {})
        }
    }

    // 接收插件面板的修改
    updatePlugins(plugins: Record<string, unknown>) {
        this.formData.plugins = plugins
    }

    // 构造提交内容
    buildPayload(): ApisixPluginConfigUpsert {
        return {
            desc: this.formData.desc.trim(),
            plugins: this.formData.plugins,
        }
    }

    // 校验并保存插件配置，至少需要一个插件。
    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        if (this.$refs.pluginPanel?.pluginsJsonError) {
            this.portal.showNotification('error', this.$t('请修正 Plugin JSON 格式错误'))
            return
        }
        if (Object.keys(this.formData.plugins || {}).length === 0) {
            this.portal.showNotification('error', this.$t('至少需要配置一个插件'))
            return
        }

        this.modalLoading = true
        try {
            const payload = this.buildPayload()
            if (this.isEditMode) {
                await api.apisixPluginConfigUpdate(this.formData.id, payload)
            } else {
                await api.apisixPluginConfigCreate(payload)
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(PluginConfigEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="isEditMode ? $t('编辑插件配置') : $t('新建插件配置')" :loading="modalLoading" confirm-class="btn-rose" @confirm="handleConfirm">
    <div class="space-y-4">
      <div v-if="isEditMode">
        <label class="block">
          <span class="form-label">{{ $t('配置 ID') }}</span>
          <input v-model="formData.id" type="text" class="input" disabled />
        </label>
        <p class="form-help">{{ $t('ID 由创建接口自动生成，编辑时不能修改') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <textarea v-model="formData.desc" rows="2" class="input resize-none"></textarea>
        </label>
        <p class="form-help">{{ $t('可选') }}</p>
      </div>

      <PluginConfigPanel ref="pluginPanel" :plugins="formData.plugins" :available-plugins="availablePlugins" :show-import="true" :routes="routes" @update:plugins="updatePlugins" />
    </div>

    <template #confirm-text>
      {{ isEditMode ? $t('保存') : $t('新建') }}
    </template>
  </BaseModal>
</template>
