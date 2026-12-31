<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import CodeEditor from '@/component/coder'
import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal, CodeEditor },
    emits: ['success']
})
class ImageBuildModal extends Vue {
    portal = usePortal()

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    buildTag = ''
    buildDockerfile = 'FROM alpine:latest\nCMD ["echo", "Hello World"]'

    // ─── 方法 ───
    // 打开弹窗并填入示例 Dockerfile
    show() {
        this.buildTag = ''
        this.buildDockerfile = 'FROM alpine:latest\nCMD ["echo", "Hello World"]'
        this.isOpen = true
    }

    // 构建镜像
    async handleConfirm() {
        if (this.modalLoading || !this.buildDockerfile.trim()) {
            return
        }
        this.modalLoading = true
        try {
            await api.dockerImageBuild(this.buildDockerfile, this.buildTag)
            this.portal.showNotification('success', this.$t('镜像构建成功'))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(ImageBuildModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('构建镜像')" :loading="modalLoading" confirm-class="btn-blue" @confirm="handleConfirm">
    <div class="space-y-4">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('镜像标签') }}</span>
          <input v-model="buildTag" type="text" :placeholder="$t('请输入镜像标签')" class="input" />
        </label>
        <p class="form-help">{{ $t('留空则使用 custom:latest') }}</p>
      </div>
      <div>
        <label class="form-label">Dockerfile</label>
        <CodeEditor v-model="buildDockerfile" filename="Dockerfile" :disabled="modalLoading" :placeholder="$t('请输入 Dockerfile 内容')" />
      </div>
    </div>

    <template #confirm-text>{{ $t('构建') }}</template>
  </BaseModal>
</template>
