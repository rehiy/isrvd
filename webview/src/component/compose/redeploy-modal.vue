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
    currentConfig: { content: string, env: string, fileModTime: number } | null = null
    showDiff = false
    activeFile: 'compose.yml' | '.env' = 'compose.yml'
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
        return this.composeFileModTime
            ? this.$t('文件更新时间：{0}', new Date(this.composeFileModTime * 1000).toLocaleString(this.portal.localeMeta.tag, { hour12: false }))
            : ''
    }

    get currentConfigLabel() {
        const time = this.currentConfig?.fileModTime
        const label = this.$t('当前配置')
        return time ? `${label} · ${new Date(time * 1000).toLocaleString(this.portal.localeMeta.tag, { hour12: false })}` : label
    }

    get configWarning() {
        return this.loadedRevision
            ? this.$t('历史配置将替换当前配置并重建实例；数据卷与数据库内容不会恢复。')
            : this.$t(this.target === 'docker' ? '重建将停止并替换关联容器。' : '更新将替换运行中的服务实例。')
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
        this.activeFile = 'compose.yml'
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
                    this.currentConfig = { content: this.loadedContent, env: this.loadedEnv, fileModTime: payload.fileModTime || 0 }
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
  <BaseModal v-model="isOpen" :title="title" :loading="busy" :confirm-loading="submitting" inline-footer-note allow-close-while-loading :close-disabled="submitting" :confirm-disabled="!canSubmit" max-width-class="max-w-6xl" body-class="px-4 py-4 sm:px-6 overflow-y-auto space-y-4" confirm-class="btn-emerald" @confirm="handleConfirm">
    <section class="space-y-2" :aria-label="$t('配置版本')">
      <h2 class="text-sm font-semibold text-slate-700">{{ $t('配置版本') }}</h2>
      <div class="compose-version-toolbar">
        <select v-if="canReadHistory" v-model="selectedRevision" class="input compose-version-select" :aria-label="$t('配置版本')" :title="configDetails" :disabled="busy || historyLoading || !!pendingSwitch" @change="requestLoad(false, selectedRevision)">
          <option value="">{{ currentConfigLabel }}</option>
          <option v-if="loadedVersionMissing" :value="loadedRevision" disabled>{{ $t('已加载的历史配置') }}</option>
          <option v-for="record in history" :key="record.id" :value="record.id" :disabled="!record.hasSnapshot">{{ historyLabel(record) }}</option>
        </select>
        <p v-else class="text-sm font-semibold text-slate-700 flex-1 min-w-0" :title="configDetails">{{ currentConfigLabel }}</p>
        <div class="action-group flex-wrap">
          <button v-if="canReadHistory" type="button" class="btn btn-secondary btn-square" :disabled="busy || historyLoading" :aria-busy="historyLoading" :aria-label="$t('刷新部署记录')" :title="$t('刷新部署记录')" @click="loadHistory">
            <i :class="historyLoading ? 'fas fa-spinner fa-spin' : 'fas fa-clock-rotate-left'" aria-hidden="true"></i>
          </button>
          <button type="button" class="btn btn-secondary" :disabled="busy || !!pendingSwitch" :aria-busy="refreshing" :title="refreshTitle" @click="requestLoad(true)">
            <i :class="refreshing ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('从运行态读取') }}
          </button>
        </div>
      </div>
      <p v-if="canReadHistory && historyError" class="text-sm text-red-500" role="alert">{{ $t('部署记录加载失败') }}</p>
    </section>

    <div v-if="pendingSwitch" class="modal-warning" role="alert">
      <p class="mb-2">{{ $t('当前修改尚未提交，切换配置将丢弃这些修改。') }}</p>
      <div class="flex flex-wrap gap-2">
        <button type="button" class="btn btn-secondary" @click="pendingSwitch = null">{{ $t('保留编辑') }}</button>
        <button type="button" class="btn btn-amber" @click="discardAndLoad"><i class="fas fa-rotate-left"></i>{{ $t('放弃修改并切换') }}</button>
      </div>
    </div>
    <div v-if="loadError" class="flex flex-wrap items-center gap-2" role="alert">
      <span class="text-sm text-red-500">{{ loadedContent ? $t('配置加载失败，已保留原内容') : $t('配置加载失败') }}</span>
      <button type="button" class="btn-icon-sm" :title="$t('重试加载配置')" @click="requestLoad(lastLoad.force, lastLoad.revision)"><i class="fas fa-rotate"></i></button>
    </div>
    <section class="space-y-3" :aria-label="$t('配置文件')" :aria-busy="modalLoading">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="inline-info flex-wrap">
          <h2 class="text-sm font-semibold text-slate-700">{{ $t('配置文件') }}</h2>
          <span v-if="modalLoading" class="text-xs text-slate-500" role="status" :aria-label="$t('正在读取配置...')"><i class="fas fa-spinner fa-spin" aria-hidden="true"></i></span>
          <span v-if="dirty" class="text-xs text-amber-600" role="status">{{ $t('未提交修改') }}</span>
        </div>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !diffFiles.length" :aria-expanded="showDiff && !!diffFiles.length" @click="showDiff = !showDiff">
          <i class="fas fa-code-compare" aria-hidden="true"></i>{{ showDiff && diffFiles.length ? $t('返回编辑') : $t('查看改动') }}
        </button>
      </div>
      <div v-if="showDiff && diffFiles.length" class="space-y-3">
        <p class="text-xs text-slate-500">{{ $t('已读取配置 → 待提交配置') }}</p>
        <ConfigDiff v-for="file in diffFiles" :key="file.filename" v-bind="file" />
        <p class="form-help">{{ $t('对比已读取的文本，不代表实时配置或部署结果。') }}</p>
      </div>
      <div v-show="!showDiff || !diffFiles.length" class="space-y-3">
        <div class="tab-group w-fit lg:hidden" role="group" :aria-label="$t('配置文件')">
          <button type="button" class="tab-btn font-mono" :class="activeFile === 'compose.yml' ? 'tab-btn-active' : 'tab-btn-inactive'" :aria-pressed="activeFile === 'compose.yml'" :disabled="busy" @click="activeFile = 'compose.yml'">compose.yml</button>
          <button type="button" class="tab-btn font-mono" :class="activeFile === '.env' ? 'tab-btn-active' : 'tab-btn-inactive'" :aria-pressed="activeFile === '.env'" :disabled="busy" @click="activeFile = '.env'">.env</button>
        </div>
        <div class="compose-editor-grid grid gap-4 lg:grid-cols-2">
          <div class="min-w-0" :class="activeFile === 'compose.yml' ? '' : 'hidden lg:block'" @focusin="activeFile = 'compose.yml'">
            <ComposeEditor v-model="composeContent" class="editor-file" :disabled="busy" :line-wrapping="false" height="clamp(220px, calc(100dvh - var(--compose-editor-offset)), 560px)">
              <template #help>
                <p class="form-help" :class="loadedRevision ? 'text-amber-700' : 'text-slate-500'" :title="warning">{{ configWarning }}</p>
              </template>
            </ComposeEditor>
          </div>
          <div class="min-w-0" :class="activeFile === '.env' ? '' : 'hidden lg:block'" @focusin="activeFile = '.env'">
            <ComposeEditor v-model="envContent" class="editor-file" filename=".env" :disabled="busy" :line-wrapping="false" height="clamp(220px, calc(100dvh - var(--compose-editor-offset)), 560px)">
              <template #help>
                <p class="form-help">{{ $t('每行 KEY=VALUE，用于 Compose 变量插值') }}</p>
                <p class="form-help lg:hidden" :class="loadedRevision ? 'text-amber-700' : 'text-slate-500'" :title="warning">{{ configWarning }}</p>
              </template>
            </ComposeEditor>
          </div>
        </div>
      </div>
      <p v-if="showDiff && diffFiles.length" class="form-help" :class="loadedRevision ? 'text-amber-700' : 'text-slate-500'" :title="warning">{{ configWarning }}</p>
    </section>

    <template #confirm-text>{{ confirmText }}</template>
  </BaseModal>
</template>
