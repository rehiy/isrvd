<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CronJob, CronJobCreate, CronTypeInfo, DockerContainerInfo, DockerImageInfo } from '@/service/types'

import CodeEditor from '@/component/coder'
import ContainerSelect from '@/component/docker/container-select.vue'
import ImageSelect from '@/component/docker/image-select.vue'
import BaseModal from '@/component/modal.vue'
import ToggleCard from '@/component/toggle-card.vue'

type CronJobDraft = Omit<CronJobCreate, 'timeout'> & { timeout: number | '' }

// 表单初始值
const defaultFormData = (type = 'SHELL'): CronJobDraft => ({
    name: '',
    schedule: '',
    type: type as CronJobCreate['type'],
    content: '',
    workDir: '',
    image: '',
    container: '',
    volumes: '',
    timeout: 0,
    enabled: true,
    description: ''
})

@Component({
    expose: ['show'],
    components: { BaseModal, CodeEditor, ImageSelect, ContainerSelect, ToggleCard },
    emits: ['success']
})
class JobEditModal extends Vue {
    portal = usePortal()
    @Setup(useId) readonly formId!: string

    isOpen = false
    modalLoading = false
    isEditMode = false
    jobID = ''
    types: CronTypeInfo[] = []
    formData = defaultFormData()

    images: DockerImageInfo[] = []
    containers: DockerContainerInfo[] = []

    // Docker 是否可用
    get dockerAvailable() {
        return this.portal.serviceAvailability.docker
    }

    // 是否可查询容器列表
    get canLoadDockerContainers() {
        return this.portal.hasPerm('GET /api/docker/containers')
    }

    // 是否可查询镜像列表
    get canLoadDockerImages() {
        return this.portal.hasPerm('GET /api/docker/images')
    }

    // 当前类型是否在容器中运行
    get isDockerType() {
        return this.formData.type === 'DOCKER_TMP' || this.formData.type === 'DOCKER_CTR'
    }

    // 打开任务弹窗，Docker 不可用时隐藏容器类任务。
    show(job: CronJob | null = null, types: CronTypeInfo[] = []) {
        this.types = this.dockerAvailable
            ? types
            : types.filter(type => type.value !== 'DOCKER_TMP' && type.value !== 'DOCKER_CTR')
        this.isEditMode = !!job
        if (job) {
            this.jobID = job.id
            this.formData = {
                name: job.name,
                schedule: job.schedule,
                type: job.type,
                content: job.content,
                workDir: job.workDir,
                image: job.image || '',
                container: job.container || '',
                volumes: job.volumes || '',
                timeout: job.timeout,
                enabled: job.enabled,
                description: job.description
            }
        } else {
            this.jobID = ''
            this.formData = defaultFormData(this.types[0]?.value)
        }
        this.isOpen = true
        void this.loadDockerData()
    }

    // 按权限加载可选的镜像与容器
    async loadDockerData() {
        this.images = []
        this.containers = []
        const requests: Promise<void>[] = []
        if (this.canLoadDockerImages) {
            requests.push(api.dockerImageList(false).then(res => { this.images = res.payload || [] }))
        }
        if (this.canLoadDockerContainers) {
            requests.push(api.dockerContainerList(true).then(res => { this.containers = res.payload || [] }))
        }
        await Promise.allSettled(requests)
    }

    // 校验并保存计划任务。
    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        if (!this.formData.name || !this.formData.schedule || !this.formData.content) {
            this.portal.showNotification('error', this.$t('请填写必填项：名称、执行计划、脚本内容'))
            return
        }
        if (this.formData.type === 'DOCKER_TMP' && !this.formData.image) {
            this.portal.showNotification('error', this.$t('DOCKER 镜像类型请填写镜像名'))
            return
        }
        if (this.formData.type === 'DOCKER_CTR' && !this.formData.container) {
            this.portal.showNotification('error', this.$t('DOCKER 容器类型请填写目标容器名'))
            return
        }
        const { timeout } = this.formData
        const payload: CronJobCreate = { ...this.formData, timeout: timeout === '' ? 0 : timeout }
        this.modalLoading = true
        try {
            if (this.isEditMode) {
                await api.cronJobUpdate(this.jobID, payload)
                this.portal.showNotification('success', this.$t('任务已更新'))
            } else {
                await api.cronJobCreate(payload)
                this.portal.showNotification('success', this.$t('任务已创建'))
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(JobEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="isEditMode ? $t('编辑计划任务') : $t('新建计划任务')" :loading="modalLoading" :confirm-form="formId">
    <template #confirm-text>{{ isEditMode ? $t('保存') : $t('新建') }}</template>

    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('任务名称') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.name" type="text" class="input" :placeholder="$t('请输入任务名称')" />
        </label>
        <p class="form-help">{{ $t('例如：每日备份') }}</p>
      </div>

      <div>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <textarea v-model="formData.description" rows="2" class="input resize-none" />
        </label>
        <p class="form-help">{{ $t('可选') }}</p>
      </div>

      <div class="form-grid form-grid-md">
        <div>
          <div class="form-label">
            <label for="cron-job-schedule">{{ $t('执行计划') }}</label> <span class="text-red-500">*</span>
            <a href="https://crontab.guru" target="_blank" rel="noreferrer" class="ml-1 text-primary-500 hover:underline normal-case font-normal">{{ $t('格式参考') }}</a>
          </div>
          <input id="cron-job-schedule" v-model="formData.schedule" type="text" class="input font-mono" />
          <p class="form-help">{{ $t('标准 cron 表达式，例如：每天 2 点可填 0 2 * * *') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('脚本类型') }} <span class="text-red-500">*</span></span>
            <select v-model="formData.type" class="input">
              <option v-for="t in types" :key="t.value" :value="t.value">{{ $t(t.label) }}</option>
            </select>
          </label>
        </div>
      </div>

      <!-- DOCKER_TMP：镜像选择 + 额外挂载 -->
      <template v-if="formData.type === 'DOCKER_TMP'">
        <div>
          <label class="form-label">{{ $t('镜像名') }} <span class="text-red-500">*</span></label>
          <ImageSelect v-if="canLoadDockerImages" v-model="formData.image" :images="images" :placeholder="$t('请输入或选择镜像名')" />
          <input v-else v-model="formData.image" type="text" class="input" :placeholder="$t('请输入镜像名')" />
          <p class="form-help">{{ $t('例如：python:3.12-slim、nginx:alpine') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('额外挂载') }}</span>
            <textarea v-model="formData.volumes" rows="2" class="input font-mono resize-none" />
          </label>
          <p class="form-help">{{ $t('可选') }} · {{ $t('每行 /host:/container[:ro]，例如：/data/files:/data:ro') }}</p>
        </div>
      </template>

      <!-- DOCKER_CTR：容器选择 -->
      <div v-if="formData.type === 'DOCKER_CTR'">
        <label class="form-label">{{ $t('目标容器') }} <span class="text-red-500">*</span></label>
        <ContainerSelect v-if="canLoadDockerContainers" v-model="formData.container" :containers="containers" :placeholder="$t('请输入或选择容器名')" />
        <input v-else v-model="formData.container" type="text" class="input" :placeholder="$t('请输入容器名')" />
      </div>

      <div :class="{ 'form-grid form-grid-md': !isDockerType }">
        <div v-if="!isDockerType">
          <label class="block">
            <span class="form-label">{{ $t('工作目录') }}</span>
            <input v-model="formData.workDir" type="text" class="input font-mono" />
          </label>
          <p class="form-help">{{ $t('留空则使用当前目录') }}</p>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('超时时间（秒）') }}</span>
            <input v-model.number="formData.timeout" type="number" min="0" class="input" />
          </label>
          <p class="form-help">{{ $t('0 或留空表示不限制') }}</p>
        </div>
      </div>

      <div>
        <label class="form-label">{{ $t('脚本内容') }} <span class="text-red-500">*</span></label>
        <CodeEditor v-model="formData.content" :label="$t('脚本内容')" :disabled="modalLoading" :placeholder="'#!/bin/bash\necho &quot;hello&quot;'" />
      </div>

      <ToggleCard v-model="formData.enabled" :label="$t('状态')" :desc="$t('启用后任务将按计划执行')" />
    </form>
  </BaseModal>
</template>
