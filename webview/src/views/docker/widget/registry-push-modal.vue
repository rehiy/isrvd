<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerRegistryInfo, DockerImageInfo } from '@/service/types'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class RegistryPushModal extends Vue {
    portal = usePortal()

    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    registries: DockerRegistryInfo[] = []
    localImages: DockerImageInfo[] = []
    pushForm = { image: '', registryUrl: '', namespace: '' }

    // ─── 计算属性 ───
    // 可推送的本地镜像标签
    get imageTagOptions() {
        const tags: string[] = []
        for (const img of this.localImages) {
            for (const tag of img.repoTags) {
                if (tag !== '<none>:<none>') {
                    tags.push(tag)
                }
            }
        }
        return tags
    }

    // 推送后的完整镜像地址
    get pushTargetPreview() {
        const registry = this.pushForm.registryUrl || 'registry'
        const ns = this.pushForm.namespace ? this.pushForm.namespace + '/' : ''
        let imageName = this.pushForm.image || 'image:tag'
        const lastSlash = imageName.lastIndexOf('/')
        if (lastSlash >= 0) {
            imageName = imageName.substring(lastSlash + 1)
        }
        return registry + '/' + ns + imageName
    }

    // ─── 方法 ───
    // 加载带标签的本地镜像
    async loadLocalImages() {
        const res = await api.dockerImageList(false)
        this.localImages = (res.payload || []).filter((img: DockerImageInfo) => img.repoTags && img.repoTags.length > 0)
    }

    // 打开弹窗，可预先填入仓库与镜像
    show(allRegistries: DockerRegistryInfo[], registry: DockerRegistryInfo | null = null, prefillImage = '') {
        this.registries = allRegistries
        this.pushForm = {
            image: prefillImage,
            registryUrl: registry ? registry.url : '',
            namespace: ''
        }
        this.loadLocalImages()
        this.isOpen = true
    }

    // 推送镜像
    async handleConfirm() {
        if (this.modalLoading || !this.pushForm.image.trim() || !this.pushForm.registryUrl.trim()) {
            return
        }
        this.modalLoading = true
        try {
            await api.dockerImagePush(this.pushForm.image, this.pushForm.registryUrl, this.pushForm.namespace.trim())
            this.portal.showNotification('success', this.$t('镜像推送成功'))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(RegistryPushModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('推送镜像到仓库')" :loading="modalLoading" confirm-class="btn-blue" :confirm-form="formId">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('本地镜像') }}</span>
          <select v-model="pushForm.image" class="input" required>
            <option value="" disabled>{{ $t('请选择镜像') }}</option>
            <option v-for="tag in imageTagOptions" :key="tag" :value="tag">{{ tag }}</option>
          </select>
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('目标仓库地址') }}</span>
          <select v-model="pushForm.registryUrl" class="input" required>
            <option value="" disabled>{{ $t('请选择仓库') }}</option>
            <option v-for="reg in registries" :key="reg.url" :value="reg.url">{{ reg.name }} ({{ reg.url }}){{ reg.description ? ' - ' + reg.description : '' }}</option>
          </select>
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('命名空间') }}</span>
          <input v-model="pushForm.namespace" type="text" class="input" />
        </label>
        <p class="form-help">{{ $t('可选，镜像将被推送为：{0}', pushTargetPreview) }}</p>
      </div>
    </form>

    <template #confirm-text>{{ $t('推送') }}</template>
  </BaseModal>
</template>
