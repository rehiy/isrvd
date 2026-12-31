<script lang="ts">
import { isAxiosError } from 'axios'
import { Component, Prop, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { APIResponse } from '@/service/client'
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
    portal = usePortal()

    @Prop({ type: String, required: true }) readonly target!: ComposeDeployTarget
    @Prop({ type: String, required: true }) readonly resourceName!: string
    @Prop({ type: String, required: true }) readonly title!: string
    @Prop({ type: String, required: true }) readonly warning!: string
    @Prop({ type: String, required: true }) readonly refreshTitle!: string
    @Prop({ type: String, required: true }) readonly successMessage!: string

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
    historyError = ''
    historyLoading = false
    loadError = ''
    submitting = false
    loadedContent = ''
    loadedEnv = ''
    currentConfig: { content: string, env: string, fileModTime: number } | null = null
    showDiff = false
    activeFile: 'compose.yml' | '.env' = 'compose.yml'
    lastLoad = { force: false, revision: '' }
    loadGeneration = 0

    // 是否可查看部署历史
    get canReadHistory() {
        return this.portal.hasPerm(`GET /api/compose/${this.target}/:name/history`)
    }

    // 是否正在加载或提交
    get busy() {
        return this.modalLoading || this.submitting
    }

    // 是否正在强制刷新配置
    get refreshing() {
        return this.modalLoading && this.lastLoad.force
    }

    // 内容是否相对加载时有修改
    get dirty() {
        return this.composeContent !== this.loadedContent || this.envContent !== this.loadedEnv
    }

    // 需要提交的 .env 内容，未修改时不提交
    get envContentToSubmit() {
        return this.loadedRevision || this.envContent !== this.loadedEnv ? this.envContent : undefined
    }

    // 当前配置与待提交内容的差异文件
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

    // 是否有内容可提交
    get canSubmit() {
        return !!this.composeContent.trim() && (this.dirty || !!this.loadedRevision || this.applyRuntimeConfig)
    }

    // 已载入的历史版本是否已不在列表中
    get loadedVersionMissing() {
        return this.loadedRevision && !this.history.some(record => record.id === this.loadedRevision)
    }

    // 确认按钮文案
    get confirmText() {
        if (this.target === 'swarm') {
            return this.loadedRevision ? this.$t('使用此配置更新') : this.$t('提交更新')
        }
        return this.loadedRevision ? this.$t('使用此配置重建') : this.$t('更新并重建')
    }

    // 配置文件的更新时间说明
    get configDetails() {
        return this.composeFileModTime
            ? this.$t('文件更新时间：{0}', new Date(this.composeFileModTime * 1000).toLocaleString(this.portal.localeMeta.tag, { hour12: false }))
            : ''
    }

    // 版本列表中当前配置的名称
    get currentConfigLabel() {
        const time = this.currentConfig?.fileModTime
        const label = this.$t('当前配置')
        return time ? `${label} · ${new Date(time * 1000).toLocaleString(this.portal.localeMeta.tag, { hour12: false })}` : label
    }

    // 提交前的影响说明
    get configWarning() {
        return this.loadedRevision
            ? this.$t('历史配置将替换当前配置并重建实例；数据卷与数据库内容不会恢复')
            : this.$t(this.target === 'docker' ? '重建将停止并替换关联容器' : '更新将替换运行中的服务实例')
    }

    // 关闭时作废未完成的请求
    @Watch('isOpen')
    onOpenChange(open: boolean) {
        if (!open) {
            this.loadGeneration++
            this.modalLoading = false
            this.historyLoading = false
            this.submitting = false
        }
    }

    // 历史版本的显示名称
    historyLabel(record: ComposeHistoryInfo) {
        const actions = { snapshot: this.$t('变更前'), deploy: this.$t('部署'), redeploy: this.$t('重部署') }
        return `${new Date(record.time).toLocaleString(this.portal.localeMeta.tag, { hour12: false })} · ${actions[record.action]} · ${record.success ? this.$t('成功') : this.$t('失败')}${record.hasSnapshot ? '' : this.$t(' · 无快照')}`
    }

    // 重置状态并打开弹窗，依次加载当前配置和部署记录。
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
        this.historyError = ''
        this.historyLoading = false
        this.loadError = ''
        this.submitting = false
        this.loadedContent = ''
        this.loadedEnv = ''
        this.currentConfig = null
        this.showDiff = false
        this.activeFile = 'compose.yml'
        this.isOpen = true
        await this.loadCompose()
        if (generation === this.loadGeneration && this.isOpen && this.canReadHistory) {
            await this.loadHistory()
        }
    }

    // 从接口错误中提取提示，没有具体信息时使用默认说明
    private readErrorMessage(error: unknown, label: string) {
        if (!isAxiosError<APIResponse>(error)) {
            return label
        }
        if (error.response) {
            const message = error.response.data?.message
            const detail = (typeof message === 'string' && message.trim()) || `${this.$t('请求失败')}: ${error.response.status}`
            return `${label}: ${detail}`
        }
        if (error.request || error.code === 'ERR_NETWORK') {
            return `${label}: ${this.$t('网络连接失败，请检查网络')}`
        }
        return label
    }

    // 加载部署记录，弹窗关闭或重新打开后丢弃旧结果。
    async loadHistory() {
        if (this.busy || this.historyLoading) {
            return
        }
        const generation = this.loadGeneration
        this.historyLoading = true
        this.historyError = ''
        try {
            const history = (await api.composeHistoryList(this.target, this.resolvedName)).payload || []
            if (generation === this.loadGeneration && this.isOpen) {
                this.history = history
            }
        } catch (error) {
            if (generation === this.loadGeneration && this.isOpen) {
                this.historyError = this.readErrorMessage(error, this.$t('部署记录加载失败'))
            }
        } finally {
            if (generation === this.loadGeneration) {
                this.historyLoading = false
            }
        }
    }

    // 加载待编辑配置：指定 revision 取历史版本，force 则从运行态重新反推。
    async loadCompose(force = false, revision = '') {
        const generation = this.loadGeneration
        this.modalLoading = true
        this.loadError = ''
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
        } catch (error) {
            if (generation !== this.loadGeneration || !this.isOpen) {
                return
            }
            this.selectedRevision = this.loadedRevision
            const label = this.$t(this.loadedContent ? '配置加载失败，已保留原内容' : '配置加载失败')
            this.loadError = this.readErrorMessage(error, label)
        } finally {
            if (generation === this.loadGeneration) {
                this.modalLoading = false
            }
        }
    }

    // 切换配置来源，存在未提交修改时先请求确认。
    async requestLoad(force = false, revision = '') {
        if (this.busy) {
            return
        }
        this.selectedRevision = this.loadedRevision
        if (this.dirty) {
            this.portal.showConfirm({
                title: this.$t('放弃修改并切换'),
                message: this.$t('当前修改尚未提交，切换配置将丢弃这些修改。'),
                icon: force ? 'fa-rotate' : 'fa-right-left',
                iconColor: 'amber',
                confirmText: this.$t('切换配置'),
                danger: true,
                onConfirm: () => this.loadCompose(force, revision)
            })
            return
        }
        await this.loadCompose(force, revision)
    }

    // 提交重建；关闭后重新打开的弹窗不受上一次提交结果影响。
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
  <BaseModal v-model="isOpen" :title="title" :loading="busy" :confirm-loading="submitting" :confirm-disabled="!canSubmit" body-class="px-4 py-4 sm:px-6 overflow-y-auto space-y-4" confirm-class="btn-blue" :footer-note-tone="loadedRevision ? 'warning' : 'info'" @confirm="handleConfirm">
    <section class="space-y-2" :aria-label="$t('配置版本')">
      <h2 class="config-section-title">{{ $t('配置版本') }}</h2>
      <div class="compose-version-toolbar">
        <select v-if="canReadHistory" v-model="selectedRevision" class="input compose-version-select" :aria-label="$t('配置版本')" :title="configDetails" :disabled="busy || historyLoading" @change="requestLoad(false, selectedRevision)">
          <option value="">{{ currentConfigLabel }}</option>
          <option v-if="loadedVersionMissing" :value="loadedRevision" disabled>{{ $t('已加载的历史配置') }}</option>
          <option v-for="record in history" :key="record.id" :value="record.id" :disabled="!record.hasSnapshot">{{ historyLabel(record) }}</option>
        </select>
        <p v-else class="text-sm font-semibold text-slate-700 flex-1 min-w-0" :title="configDetails">{{ currentConfigLabel }}</p>
        <div class="action-group flex-wrap">
          <button v-if="canReadHistory" type="button" class="btn btn-secondary btn-square" :disabled="busy || historyLoading" :aria-busy="historyLoading" :aria-label="$t('刷新部署记录')" :title="$t('刷新部署记录')" @click="loadHistory">
            <i :class="historyLoading ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>
          </button>
          <button type="button" class="btn btn-secondary" :disabled="busy" :aria-busy="refreshing" :title="refreshTitle" @click="requestLoad(true)">
            <i :class="refreshing ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('从运行态读取') }}
          </button>
        </div>
      </div>
      <p v-if="canReadHistory && historyError" class="text-sm text-red-500 break-words" role="alert">{{ historyError }}</p>
      <div v-if="loadError" class="flex items-center gap-2 text-sm text-red-500" role="alert">
        <span class="min-w-0 flex-1 break-words">{{ loadError }}</span>
        <button type="button" class="btn-icon-sm shrink-0" :disabled="busy" :aria-label="$t('重试加载配置')" :title="$t('重试加载配置')" @click="requestLoad(lastLoad.force, lastLoad.revision)"><i class="fas fa-rotate" aria-hidden="true"></i></button>
      </div>
    </section>

    <section class="space-y-3" :aria-label="$t('配置文件')" :aria-busy="modalLoading">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="inline-info flex-wrap">
          <h2 class="config-section-title">{{ $t('配置文件') }}</h2>
          <span v-if="modalLoading" class="text-xs text-slate-500" role="status" :aria-label="$t('正在读取配置...')"><i class="fas fa-spinner fa-spin" aria-hidden="true"></i></span>
          <span v-if="dirty" class="text-xs text-amber-600" role="status">{{ $t('未提交修改') }}</span>
        </div>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !diffFiles.length" :aria-expanded="showDiff && !!diffFiles.length" @click="showDiff = !showDiff">
          <i class="fas fa-code-compare" aria-hidden="true"></i>{{ showDiff && diffFiles.length ? $t('返回编辑') : $t('查看改动') }}
        </button>
      </div>
      <div v-if="showDiff && diffFiles.length" class="space-y-3">
        <ConfigDiff v-for="file in diffFiles" :key="file.filename" v-bind="file" />
        <p class="form-help">{{ $t('对比已读取的文本，不代表实时配置或部署结果') }}</p>
      </div>
      <div v-show="!showDiff || !diffFiles.length" class="space-y-3">
        <div class="tab-group w-fit lg:hidden" role="group" :aria-label="$t('配置文件')">
          <button type="button" class="tab-btn font-mono" :class="activeFile === 'compose.yml' ? 'tab-btn-active' : 'tab-btn-inactive'" :aria-pressed="activeFile === 'compose.yml'" :disabled="busy" @click="activeFile = 'compose.yml'">compose.yml</button>
          <button type="button" class="tab-btn font-mono" :class="activeFile === '.env' ? 'tab-btn-active' : 'tab-btn-inactive'" :aria-pressed="activeFile === '.env'" :disabled="busy" @click="activeFile = '.env'">.env</button>
        </div>
        <div class="compose-editor-grid grid gap-4 lg:grid-cols-2">
          <div class="min-w-0" :class="activeFile === 'compose.yml' ? '' : 'hidden lg:block'" @focusin="activeFile = 'compose.yml'">
            <ComposeEditor v-model="composeContent" class="editor-file" :disabled="busy" :line-wrapping="false" height="clamp(220px, calc(100dvh - var(--compose-editor-offset)), 560px)" />
          </div>
          <div class="min-w-0" :class="activeFile === '.env' ? '' : 'hidden lg:block'" @focusin="activeFile = '.env'">
            <ComposeEditor v-model="envContent" class="editor-file" filename=".env" :disabled="busy" :line-wrapping="false" height="clamp(220px, calc(100dvh - var(--compose-editor-offset)), 560px)" />
          </div>
        </div>
      </div>
    </section>

    <template #footer-note>
      <p :title="warning">{{ configWarning }}</p>
    </template>
    <template #confirm-text>{{ confirmText }}</template>
  </BaseModal>
</template>
