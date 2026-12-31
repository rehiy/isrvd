<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerRegistryInfo, DockerRegistryUpsert } from '@/service/types'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class RegistryEditModal extends Vue {
    portal = usePortal()

    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    // 编辑时保存原始 URL，用于后端定位
    originalUrl = ''
    formData: DockerRegistryUpsert = { name: '', url: '', username: '', password: '', description: '' }

    // ─── 计算属性 ───
    // 是否为编辑模式
    get isEdit() {
        return this.originalUrl !== ''
    }

    // 弹窗标题
    get title() {
        return this.isEdit ? this.$t('编辑镜像仓库') : this.$t('添加仓库')
    }

    // ─── 方法 ───
    // 打开仓库弹窗；编辑时不回填密码。
    show(registry: DockerRegistryInfo | null = null) {
        if (registry) {
            this.originalUrl = registry.url
            this.formData = {
                name: registry.name,
                url: registry.url,
                username: registry.username,
                password: '',
                description: registry.description
            }
        } else {
            this.originalUrl = ''
            this.formData = { name: '', url: '', username: '', password: '', description: '' }
        }
        this.isOpen = true
    }

    // 创建或更新镜像仓库。
    async handleConfirm() {
        if (this.modalLoading || !this.formData.name?.trim() || !this.formData.url?.trim()) {
            return
        }
        this.modalLoading = true
        try {
            if (this.isEdit) {
                await api.dockerRegistryUpdate(this.originalUrl, this.formData)
                this.portal.showNotification('success', this.$t('仓库更新成功'))
            } else {
                await api.dockerRegistryCreate(this.formData)
                this.portal.showNotification('success', this.$t('仓库添加成功'))
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(RegistryEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="title" :loading="modalLoading" confirm-class="btn-purple" :confirm-form="formId">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('名称') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.name" type="text" :placeholder="$t('请输入仓库名称')" required class="input" />
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('仓库地址') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.url" type="text" :placeholder="$t('请输入仓库地址')" required class="input" />
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <input v-model="formData.description" type="text" :placeholder="$t('请输入仓库描述')" class="input" />
        </label>
        <p class="form-help">{{ $t('可选') }}</p>
      </div>
      <div class="form-grid form-grid-md gap-3">
        <div>
          <label class="block">
            <span class="form-label">{{ $t('用户名') }}</span>
            <input v-model="formData.username" type="text" :placeholder="$t('请输入用户名')" class="input" autocomplete="off" />
          </label>
          <p class="form-help">{{ $t('可选') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('密码') }}</span>
            <input v-model="formData.password" type="password" :placeholder="isEdit ? $t('留空则保持不变') : $t('请输入仓库密码')" class="input" autocomplete="new-password" />
          </label>
          <p class="form-help">{{ $t('可选') }}</p>
        </div>
      </div>
    </form>

    <template #confirm-text>{{ isEdit ? $t('保存') : $t('添加') }}</template>
  </BaseModal>
</template>
