<script lang="ts">
import { Component, Prop, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ComposeDeployTarget, ComposeHistoryInfo } from '@/service/types'

import ComposeEditor from '@/component/compose/compose-editor.vue'
import ConfigDiff from '@/component/compose/config-diff.vue'
import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal, ComposeEditor, ConfigDiff },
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
    isOpen = false
    modalLoading = false
    composeContent = ''
    envContent = ''
    applyRuntimeConfig = false
    composeFileModTime = 0
    composeSource: 'file' | 'runtime' | '' = ''
    resolvedName = ''
    projectName = ''
    history: ComposeHistoryInfo[] = []
    selectedRevision = ''
    loadedRevision = ''
    historyError = false
    historyLoading = false
    loadError = false
    submitting = false
    loadedContent = ''
    loadedEnv = ''
    currentConfig: { content: string, env: string } | null = null
    showDiff = false
    pendingSwitch: { force: boolean, revision: string } | null = null
    lastLoad = { force: false, revision: '' }
    loadGeneration = 0

    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.loadGeneration++
            this.modalLoading = false
            this.historyLoading = false
            this.submitting = false
        }
    }

    get canReadHistory() {
        return this.portal.hasPerm(`GET /api/compose/${this.target}/:name/history`)
    }

    get busy() {
        return this.modalLoading || this.submitting
    }

    get refreshing() {
        return this.modalLoading && this.lastLoad.force
    }

    get dirty() {
        return this.composeContent !== this.loadedContent || this.envContent !== this.loadedEnv
    }

    get envContentToSubmit() {
        return this.loadedRevision || this.envContent !== this.loadedEnv ? this.envContent : undefined
    }

    get diffFiles() {
        const current = this.currentConfig
        if (!current) {
            return []
        }
        const files = [{ filename: 'compose.yml', before: current.content, after: this.composeContent }]
        const env = this.envContentToSubmit
        if (env !== undefined) {
            files.push({ filename: '.env', before: current.env, after: env })
        }
        return files.filter(file => file.before !== file.after)
    }

    get canSubmit() {
        return !this.pendingSwitch && !!this.composeContent.trim() && (this.dirty || !!this.loadedRevision || this.applyRuntimeConfig)
    }

    get loadedVersionMissing() {
        return this.loadedRevision && !this.history.some(record => record.id === this.loadedRevision)
    }

    get confirmText() {
        if (this.target === 'swarm') {
            return this.loadedRevision ? this.$t('使用此配置更新') : this.$t('提交更新')
        }
        return this.loadedRevision ? this.$t('使用此配置重建') : this.$t('更新并重建')
    }

    historyLabel(record: ComposeHistoryInfo) {
        const actions = { snapshot: this.$t('变更前'), deploy: this.$t('部署'), redeploy: this.$t('重部署') }
        return `${new Date(record.time).toLocaleString(this.portal.localeMeta.tag, { hour12: false })} · ${actions[record.action]} · ${record.success ? this.$t('成功') : this.$t('失败')}${record.hasSnapshot ? '' : this.$t(' · 无快照')}`
    }

    get configDetails() {
        const parts: string[] = []
        if (this.composeSource === 'runtime') {
            parts.push(this.$t('当前为运行态反推结果，建议核对后再提交'))
        }
        if (this.composeFileModTime) {
            parts.push(this.$t('文件更新时间：{0}', new Date(this.composeFileModTime * 1000).toLocaleString(this.portal.localeMeta.tag, { hour12: false })))
        }
        return parts.join('；')
    }

    async show() {
        const generation = ++this.loadGeneration
        this.resolvedName = this.resourceName
        this.projectName = ''
        this.composeContent = ''
        this.envContent = ''
        this.applyRuntimeConfig = false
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
        this.currentConfig = null
        this.showDiff = false
        this.pendingSwitch = null
        this.isOpen = true
        await this.loadCompose()
        if (generation === this.loadGeneration && this.isOpen && this.canReadHistory) {
            await this.loadHistory()
        }
    }

    async loadHistory() {
        if (this.busy || this.historyLoading) {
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
            if (!revision) {
                if (!force) {
                    this.currentConfig = { content: this.loadedContent, env: this.loadedEnv }
                } else if (this.currentConfig) {
                    this.currentConfig.env = this.loadedEnv
                }
            }
            this.showDiff = false
            this.applyRuntimeConfig = force && payload.source === 'runtime'
            this.selectedRevision = revision
            this.loadedRevision = revision
            this.composeFileModTime = payload.fileModTime || 0
            this.composeSource = payload.source || ''
            this.projectName = payload.projectName || this.resolvedName
            if (this.target === 'docker') {
                this.resolvedName = this.projectName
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
        if (this.busy) {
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
        if (!next || this.busy) {
            return
        }
        this.pendingSwitch = null
        await this.loadCompose(next.force, next.revision)
    }

    async handleConfirm() {
        if (!this.isOpen || this.busy || !this.canSubmit) {
            return
        }
        const generation = this.loadGeneration
        const data = {
            content: this.composeContent,
            envContent: this.envContentToSubmit
        }
        this.submitting = true
        try {
            if (this.target === 'docker') {
                await api.composeDockerRedeploy(this.resolvedName, data)
            } else {
                await api.composeSwarmRedeploy(this.resolvedName, data)
            }
            this.portal.showNotification('success', this.successMessage)
            if (generation === this.loadGeneration) {
                this.isOpen = false
            }
            this.$emit('success')
        } finally {
            if (generation === this.loadGeneration) {
                this.submitting = false
            }
        }
    }
}

export default toNative(RedeployModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="title" :loading="busy" allow-close-while-loading :close-disabled="submitting" :confirm-disabled="!canSubmit" max-width-class="max-w-6xl" confirm-class="btn-emerald" @confirm="handleConfirm">
    <template #header-actions>
      <button type="button" class="btn-icon-sm" :disabled="busy" :aria-busy="refreshing" :title="refreshTitle" @click="requestLoad(true)">
        <i :class="refreshing ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'"></i>
      </button>
    </template>

    <div v-if="canReadHistory" class="mb-3">
      <div class="flex items-center justify-between gap-2 mb-1">
        <label class="form-label mb-0">{{ $t('配置版本') }}</label>
        <div class="action-group-sm">
          <span v-if="dirty" class="text-xs text-amber-600">{{ $t('未提交修改') }}</span>
          <button type="button" class="btn-icon-sm" :disabled="busy || historyLoading" :aria-busy="historyLoading" :title="$t('刷新部署记录')" @click="loadHistory">
            <i :class="historyLoading ? 'fas fa-spinner fa-spin' : 'fas fa-clock-rotate-left'"></i>
          </button>
        </div>
      </div>
      <select v-model="selectedRevision" class="input" :disabled="busy || historyLoading || !!pendingSwitch" @change="requestLoad(false, selectedRevision)">
        <option value="">{{ $t('当前配置') }}</option>
        <option v-if="loadedVersionMissing" :value="loadedRevision" disabled>{{ $t('已加载的历史配置') }}</option>
        <option v-for="record in history" :key="record.id" :value="record.id" :disabled="!record.hasSnapshot">{{ historyLabel(record) }}</option>
      </select>
      <p v-if="historyLoading" class="text-xs text-slate-500 mt-1" role="status">{{ $t('正在加载部署记录...') }}</p>
      <p v-else-if="historyError" class="text-sm text-red-500 mt-1" role="alert">{{ $t('部署记录加载失败') }}</p>
      <p v-else-if="history.length === 0" class="form-help">{{ $t('暂无部署记录') }}</p>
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
    <p v-if="busy" class="text-sm text-slate-500 mb-3" role="status">{{ submitting ? $t('正在重建应用...') : $t('正在读取配置...') }}</p>
    <div v-if="diffFiles.length" class="mb-3 flex flex-wrap items-center gap-x-3 gap-y-2">
      <button type="button" class="btn btn-secondary" :aria-expanded="showDiff" @click="showDiff = !showDiff">
        <i class="fas fa-code-compare" aria-hidden="true"></i>{{ showDiff ? $t('返回编辑') : $t('查看改动') }}
      </button>
      <p v-if="showDiff" class="text-xs text-slate-500">{{ $t('已读取配置 → 待提交配置') }}</p>
    </div>
    <div v-if="showDiff && diffFiles.length" class="space-y-3">
      <ConfigDiff v-for="file in diffFiles" :key="file.filename" v-bind="file" />
      <p class="form-help">{{ $t('对比已读取的文本，不代表实时配置或部署结果。') }}</p>
    </div>
    <div v-show="!showDiff || !diffFiles.length" class="grid gap-3 sm:grid-cols-2">
      <div class="min-w-0">
        <ComposeEditor v-model="composeContent" :disabled="busy" height="min(42vh, 360px)" />
      </div>
      <div class="min-w-0">
        <ComposeEditor v-model="envContent" filename=".env" :disabled="busy" height="min(42vh, 360px)" />
      </div>
      <p v-if="configDetails" class="form-help sm:col-span-2">{{ configDetails }}</p>
    </div>
    <template #footer-note>
      <div class="modal-warning">
        <p v-if="projectName" class="font-semibold break-all">{{ $t('项目：{0}', projectName) }}</p>
        <p>{{ warning }}</p>
        <p v-if="loadedRevision">{{ $t('历史配置将替换当前配置并重建实例；数据卷与数据库内容不会恢复。') }}</p>
      </div>
    </template>
    <template #confirm-text>{{ confirmText }}</template>
  </BaseModal>
</template>
