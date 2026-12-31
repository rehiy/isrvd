<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ApisixConsumer, ApisixConsumerCreate, ApisixConsumerUpdate } from '@/service/types'

import BaseModal from '@/component/modal.vue'

import PluginConfigPanel from './plugin-config-panel.vue'

// 表单初始值
const defaultFormData = () => ({
    username: '',
    desc: '',
    plugins: {} as Record<string, unknown>,
})

@Component({
    expose: ['show'],
    components: { BaseModal, PluginConfigPanel },
    emits: ['success']
})
class ConsumerEditModal extends Vue {
    portal = usePortal()

    // ─── Refs ───
    declare $refs: { pluginPanel: InstanceType<typeof PluginConfigPanel> }

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    isEditMode = false
    availablePlugins: Record<string, { schema: Record<string, unknown> }> = {}

    formData = defaultFormData()

    // ─── 方法 ───
    // 恢复表单初始值
    resetForm() {
        Object.assign(this.formData, defaultFormData())
    }

    // 加载可用插件，无权限或失败时留空
    async loadPlugins() {
        this.availablePlugins = {}
        if (!this.portal.hasPerm('GET /api/apisix/plugins')) {
            return
        }
        const plugins = await api.apisixPluginList().catch(() => null)
        this.availablePlugins = plugins?.payload ?? {}
    }

    // 打开消费者弹窗，未传消费者时为新建。
    async show(consumer: ApisixConsumer | null = null) {
        if (this.modalLoading || this.isOpen) {
            return
        }
        if (consumer) {
            this.isEditMode = true
            this.formData = {
                username: consumer.username,
                desc: consumer.desc || '',
                plugins: consumer.plugins || {},
            }
        } else {
            this.isEditMode = false
            this.resetForm()
        }
        this.modalLoading = true
        this.isOpen = true
        try {
            await this.loadPlugins()
        } finally {
            this.modalLoading = false
        }
    }

    // 校验并保存消费者。
    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        if (!this.formData.username) {
            this.portal.showNotification('error', this.$t('消费者名称不能为空'))
            return
        }
        if (this.$refs.pluginPanel?.pluginsJsonError) {
            this.portal.showNotification('error', this.$t('请修正 Plugin JSON 格式错误'))
            return
        }
        this.modalLoading = true
        try {
            const payload: ApisixConsumerUpdate = {
                desc: this.formData.desc,
                plugins: this.formData.plugins,
            }
            if (this.isEditMode) {
                await api.apisixConsumerUpdate(this.formData.username, payload)
            } else {
                await api.apisixConsumerCreate({ username: this.formData.username, desc: payload.desc, plugins: payload.plugins } as ApisixConsumerCreate)
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(ConsumerEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="isEditMode ? $t('编辑消费者') : $t('新建消费者')" :loading="modalLoading" confirm-class="btn-violet" @confirm="handleConfirm">
    <div class="space-y-4">
      <div class="space-y-4">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('名称') }} <span class="text-red-500">*</span></span>
            <input v-model="formData.username" type="text" :disabled="isEditMode" class="input" :class="{ 'disabled:bg-slate-50 disabled:text-slate-500': isEditMode }" :placeholder="$t('请输入消费者名称')" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('描述') }}</span>
            <textarea v-model="formData.desc" rows="3" class="input"></textarea>
          </label>
          <p class="form-help">{{ $t('可选') }}</p>
        </div>
      </div>

      <PluginConfigPanel ref="pluginPanel" :plugins="formData.plugins" :available-plugins="availablePlugins" @update:plugins="formData.plugins = $event" />
    </div>

    <template #confirm-text>
      {{ isEditMode ? $t('保存') : $t('新建') }}
    </template>
  </BaseModal>
</template>
