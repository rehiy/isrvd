<script lang="ts">
import { Component, Prop, Vue, Watch, toNative } from 'vue-facing-decorator'

import { useLocaleStore, usePortal, useSwarmDeploymentStore } from '@/stores'

import api from '@/service/api'
import type { ComposeDeployResult, ComposeDeployTarget, ComposeHistoryInfo, ComposeRedeployPreview } from '@/service/types'

import ComposeEditor from '@/component/compose/compose-editor.vue'
import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal, ComposeEditor },
    emits: ['success']
})
class RedeployModal extends Vue {
    @Prop({ type: String, required: true }) readonly target!: ComposeDeployTarget
    @Prop({ type: String, required: true }) readonly resourceName!: string
    @Prop({ type: String, required: true }) readonly title!: string
    @Prop({ type: String, required: true }) readonly warning!: string
    @Prop({ type: String, required: true }) readonly refreshTitle!: string
    @Prop({ type: String, required: true }) readonly successMessage!: string

    portal = usePortal()
    locale = useLocaleStore()
    deployment = useSwarmDeploymentStore()
    isOpen = false
    modalLoading = false
    composeContent = ''
    envContent = ''
    envTouched = false
    composeFileModTime = 0
    composeSource: 'file' | 'runtime' | '' = ''
    resolvedName = ''
    history: ComposeHistoryInfo[] = []
    selectedRevision = ''
    loadedRevision = ''
    historyError = false
    historyLoading = false
    loadError = false
    submitting = false
    preview: ComposeRedeployPreview | null = null
    previewSignature = ''
    loadedContent = ''
    loadedEnv = ''
    pendingSwitch: { force: boolean, revision: string } | null = null
    lastLoad = { force: false, revision: '' }
    loadGeneration = 0

    @Watch('composeContent')
    @Watch('envContent')
    @Watch('target')
    @Watch('resolvedName')
    onPreviewInputsChanged() {
        this.preview = null
        this.previewSignature = ''
    }

    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.loadGeneration++
            this.modalLoading = false
            this.historyLoading = false
            this.submitting = false
            this.preview = null
            this.previewSignature = ''
        }
    }

    get canReadHistory() {
        return this.portal.hasPerm(`GET /api/compose/${this.target}/:name/history`)
    }

    get refreshing() {
        return this.modalLoading && !this.submitting && this.lastLoad.force
    }

    get dirty() {
        return this.composeContent !== this.loadedContent || this.envContent !== this.loadedEnv
    }

    get loadedVersionMissing() {
        return this.loadedRevision && !this.history.some(record => record.id === this.loadedRevision)
    }

    get confirmText() {
        if (!this.preview) {
            return this.$t('预览')
        }
        if (this.target === 'swarm') {
            return this.loadedRevision ? this.$t('使用此配置更新') : this.$t('提交更新')
        }
        return this.loadedRevision ? this.$t('使用此配置重建') : this.$t('更新并重建')
    }

    previewActionLabel(action: ComposeRedeployPreview['changes'][number]['action']) {
        switch (action) {
            case 'create': return this.$t('创建')
            case 'remove': return this.$t('删除服务')
            case 'recreate': return this.$t('更新并重建')
            case 'update': return this.$t('提交更新')
            default: return this.$t('当前配置')
        }
    }

    historyLabel(record: ComposeHistoryInfo) {
        const actions = { snapshot: this.$t('变更前'), deploy: this.$t('部署'), redeploy: this.$t('重部署') }
        return `${new Date(record.time).toLocaleString(this.locale.meta.tag, { hour12: false })} · ${actions[record.action]} · ${record.success ? (this.target === 'swarm' && record.action !== 'snapshot' ? this.$t('已提交') : this.$t('成功')) : this.$t('失败')}${record.hasSnapshot ? '' : this.$t(' · 无快照')}`
    }

    get composeWarning() {
        const parts = [this.warning]
        if (this.composeSource === 'runtime') {
            parts.push(this.$t('当前为运行态反推结果，建议核对后再提交'))
        }
        if (this.composeFileModTime) {
            parts.push(this.$t('文件更新时间：{0}', new Date(this.composeFileModTime * 1000).toLocaleString(this.locale.meta.tag, { hour12: false })))
        }
        return parts.join('；')
    }

    async show() {
        const generation = ++this.loadGeneration
        this.resolvedName = this.resourceName
        this.composeContent = ''
        this.envContent = ''
        this.envTouched = false
        this.composeFileModTime = 0
        this.composeSource = ''
        this.history = []
        this.selectedRevision = ''
        this.loadedRevision = ''
        this.historyError = false
        this.historyLoading = false
        this.loadError = false
        this.submitting = false
        this.loadedContent = ''
        this.loadedEnv = ''
        this.pendingSwitch = null
        this.isOpen = true
        await this.loadCompose()
        if (generation === this.loadGeneration && this.isOpen && this.canReadHistory) {
            await this.loadHistory()
        }
    }

    async loadHistory() {
        if (this.historyLoading) {
            return
        }
        const generation = this.loadGeneration
        this.historyLoading = true
        this.historyError = false
        try {
            const history = (await api.composeHistoryList(this.target, this.resolvedName)).payload || []
            if (generation === this.loadGeneration && this.isOpen) {
                this.history = history
            }
        } catch {
            if (generation === this.loadGeneration && this.isOpen) {
                this.historyError = true
            }
        } finally {
            if (generation === this.loadGeneration) {
                this.historyLoading = false
            }
        }
    }

    async loadCompose(force = false, revision = '') {
        const generation = this.loadGeneration
        this.modalLoading = true
        this.loadError = false
        this.lastLoad = { force, revision }
        try {
            const res = revision
                ? await api.composeHistoryInspect(this.target, this.resolvedName, revision)
                : this.target === 'docker'
                ? await api.composeDockerInspect(this.resolvedName, force)
                : await api.composeSwarmInspect(this.resolvedName, force)
            if (generation !== this.loadGeneration || !this.isOpen) {
                return
            }
            const payload = res.payload
            if (!payload) {
                throw new Error('配置内容为空')
            }
            this.composeContent = payload.content || ''
            this.envContent = payload.envContent || ''
            this.loadedContent = this.composeContent
            this.loadedEnv = this.envContent
            this.envTouched = !!revision
            this.selectedRevision = revision
            this.loadedRevision = revision
            this.composeFileModTime = payload.fileModTime || 0
            this.composeSource = payload.source || ''
            if (this.target === 'docker') {
                this.resolvedName = payload.projectName || this.resolvedName
            }
            if (force) {
                this.portal.showNotification('success', this.$t('已从运行态重新反推 Compose 配置'))
            }
        } catch {
            if (generation !== this.loadGeneration || !this.isOpen) {
                return
            }
            this.selectedRevision = this.loadedRevision
            this.loadError = true
        } finally {
            if (generation === this.loadGeneration) {
                this.modalLoading = false
            }
        }
    }

    async requestLoad(force = false, revision = '') {
        if (this.modalLoading) {
            return
        }
        this.selectedRevision = this.loadedRevision
        if (this.dirty) {
            this.pendingSwitch = { force, revision }
            return
        }
        this.pendingSwitch = null
        await this.loadCompose(force, revision)
    }

    async discardAndLoad() {
        const next = this.pendingSwitch
        if (!next || this.modalLoading) {
            return
        }
        this.pendingSwitch = null
        await this.loadCompose(next.force, next.revision)
    }

    onEnvContentChange(value: string) {
        this.envContent = value
        this.envTouched = true
    }

    async handleConfirm() {
        if (this.modalLoading || this.pendingSwitch || !this.composeContent.trim()) {
            return
        }
        const generation = this.loadGeneration
        const session = this.portal.sessionVersion
        const data = {
            content: this.composeContent,
            envContent: this.envTouched ? this.envContent : undefined
        }
        const signature = JSON.stringify({ target: this.target, name: this.resolvedName, ...data })
        const needsPreview = !this.preview || this.previewSignature !== signature
        this.modalLoading = true
        this.submitting = !needsPreview
        try {
            if (needsPreview) {
                const response = await api.composeRedeployPreview(this.target, this.resolvedName, data)
                const currentSignature = JSON.stringify({
                    target: this.target,
                    name: this.resolvedName,
                    content: this.composeContent,
                    envContent: this.envTouched ? this.envContent : undefined
                })
                if (generation === this.loadGeneration && this.isOpen && currentSignature === signature) {
                    this.preview = response.payload || null
                    this.previewSignature = signature
                }
                return
            }
            let deploymentResult: ComposeDeployResult | undefined
            if (this.target === 'docker') {
                await api.composeDockerRedeploy(this.resolvedName, data)
            } else {
                this.deployment.reset()
                const response = await api.composeSwarmRedeploy(this.resolvedName, data)
                deploymentResult = response.payload
            }
            if (session !== this.portal.sessionVersion) {
                return
            }
            if (generation === this.loadGeneration) {
                this.isOpen = false
            }
            if (this.target === 'swarm') {
                this.deployment.record(deploymentResult, session, this.resolvedName)
            } else {
                this.portal.showNotification('success', this.successMessage)
            }
            this.$emit('success')
        } finally {
            if (generation === this.loadGeneration) {
                this.modalLoading = false
                this.submitting = false
            }
        }
    }
}

export default toNative(RedeployModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="title" :loading="modalLoading || submitting" allow-close-while-loading :close-disabled="submitting" :confirm-disabled="!composeContent.trim() || !!pendingSwitch" max-width-class="max-w-6xl" confirm-class="btn-emerald" @confirm="handleConfirm">
    <template #header-actions>
      <button type="button" class="btn-icon-sm" :disabled="modalLoading" :title="refreshTitle" @click="requestLoad(true)">
        <i :class="refreshing ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'"></i>
      </button>
    </template>

    <div v-if="canReadHistory" class="mb-3">
      <div class="flex items-center justify-between gap-2 mb-1">
        <label class="form-label mb-0">{{ $t('配置版本') }}</label>
        <div class="action-group-sm">
          <span v-if="dirty" class="text-xs text-amber-600">{{ $t('未提交修改') }}</span>
          <button type="button" class="btn-icon-sm" :disabled="modalLoading || historyLoading" :title="historyError ? $t('重试加载部署记录') : $t('刷新部署记录')" @click="loadHistory">
            <i :class="historyLoading ? 'fas fa-spinner fa-spin' : 'fas fa-clock-rotate-left'"></i>
          </button>
        </div>
      </div>
      <select v-model="selectedRevision" class="input" :disabled="modalLoading || historyLoading || !!pendingSwitch" @change="requestLoad(false, selectedRevision)">
        <option value="">{{ $t('当前配置') }}</option>
        <option v-if="loadedVersionMissing" :value="loadedRevision" disabled>{{ $t('已加载的历史配置') }}</option>
        <option v-for="record in history" :key="record.id" :value="record.id" :disabled="!record.hasSnapshot">{{ historyLabel(record) }}</option>
      </select>
      <p v-if="historyLoading" class="text-xs text-slate-500 mt-1" role="status">{{ $t('正在加载部署记录...') }}</p>
      <p v-else-if="historyError" class="text-sm text-red-500 mt-1" role="alert">{{ $t('部署记录加载失败') }}</p>
      <p v-else-if="history.length === 0" class="form-help">{{ $t('暂无部署记录') }}</p>
      <p v-if="loadedRevision" class="text-sm text-amber-600 mt-1">{{ $t('历史配置将替换当前配置并重建实例；数据卷与数据库内容不会恢复。') }}</p>
    </div>
    <div v-if="pendingSwitch" class="modal-warning mb-3" role="alert">
      <p class="mb-2">{{ $t('当前修改尚未提交，切换配置将丢弃这些修改。') }}</p>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-secondary" @click="pendingSwitch = null">{{ $t('保留编辑') }}</button>
        <button type="button" class="btn btn-amber" @click="discardAndLoad"><i class="fas fa-rotate-left"></i>{{ $t('放弃修改并切换') }}</button>
      </div>
    </div>
    <div v-if="loadError" class="flex flex-wrap items-center gap-2 mb-3" role="alert">
      <span class="text-sm text-red-500">{{ loadedContent ? $t('配置加载失败，已保留原内容') : $t('配置加载失败') }}</span>
      <button type="button" class="btn-icon-sm" :title="$t('重试加载配置')" @click="requestLoad(lastLoad.force, lastLoad.revision)"><i class="fas fa-rotate"></i></button>
    </div>
    <p v-if="modalLoading" class="text-sm text-slate-500 mb-3" role="status">{{ submitting ? $t('正在重建应用...') : $t('正在读取配置...') }}</p>
    <div class="grid gap-3 sm:grid-cols-2">
      <div class="min-w-0">
        <ComposeEditor v-model="composeContent" :disabled="modalLoading" height="min(42vh, 360px)" />
      </div>
      <div class="min-w-0">
        <ComposeEditor filename=".env" :model-value="envContent" :disabled="modalLoading" height="min(42vh, 360px)" @update:model-value="onEnvContentChange" />
      </div>
      <div v-if="preview" class="rounded-lg border border-slate-200 bg-slate-50 p-3 sm:col-span-2">
        <p class="form-label mb-2">{{ $t('预览') }} · {{ preview.projectName }}</p>
        <ul class="flex flex-wrap gap-2">
          <li v-for="change in preview.changes" :key="change.service" class="rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs">
            <span class="font-medium">{{ change.service }}</span>
            <span class="ml-2 text-slate-500">{{ previewActionLabel(change.action) }}</span>
            <span v-if="change.action === 'recreate' && !change.configChanged" class="ml-1 text-slate-400">{{ $t('配置无变化') }}</span>
          </li>
        </ul>
      </div>
      <p v-if="composeWarning" class="modal-warning sm:col-span-2">
        <i class="fas fa-triangle-exclamation mr-1" aria-hidden="true"></i>{{ composeWarning }}
      </p>
    </div>
    <template #confirm-text>{{ confirmText }}</template>
  </BaseModal>
</template>
