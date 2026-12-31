<script lang="ts">
import axios from 'axios'
import { useId } from 'vue'
import { Component, Ref, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import BaseModal from '@/component/modal.vue'
import PageState from '@/component/page-state.vue'

@Component({
    expose: ['show'],
    components: { BaseModal, PageState },
    emits: ['success']
})
class NodeLabelModal extends Vue {
    portal = usePortal()

    // ─── Refs ───
    @Ref readonly formRef!: HTMLFormElement

    // ─── 数据属性 ───
    @Setup(useId) readonly formId!: string

    isOpen = false
    modalLoading = false
    loaded = false
    conflicted = false
    nodeId = ''
    version = 0
    nextRowId = 0
    originalLabels: Record<string, string> = {}
    rows: { id: number; key: string; value: string }[] = []

    // ─── 计算属性 ───
    // 是否可编辑标签
    get canEdit() {
        return this.portal.hasPerm('GET /api/swarm/node/:id') && this.portal.hasPerm('PUT /api/swarm/node/:id/labels')
    }

    // 返回各行标签键的校验错误。
    get rowErrors() {
        const counts = new Map<string, number>()
        for (const row of this.rows) {
            counts.set(row.key, (counts.get(row.key) || 0) + 1)
        }
        return this.rows.map(row => {
            if (row.key !== row.key.trim()) {
                return this.$t('标签键不能为空或包含首尾空白')
            }
            if (row.key && (counts.get(row.key) || 0) > 1) {
                return this.$t('标签键重复，请使用不同的键')
            }
            return ''
        })
    }

    // 是否不可保存
    get confirmDisabled() {
        return !this.loaded || this.conflicted || !this.canEdit || !this.hasChanges
            || this.rows.some(row => !row.key) || this.rowErrors.some(Boolean)
    }

    // 标签是否有修改
    get hasChanges() {
        return this.rows.length !== Object.keys(this.originalLabels).length || this.rows.some(row =>
            !Object.prototype.hasOwnProperty.call(this.originalLabels, row.key) || this.originalLabels[row.key] !== row.value
        )
    }

    // ─── 方法 ───
    // 打开标签弹窗并加载节点标签。
    async show(nodeId: string) {
        if (this.modalLoading || this.isOpen || !this.canEdit) {
            return
        }
        this.nodeId = nodeId
        this.version = 0
        this.originalLabels = {}
        this.rows = []
        this.nextRowId = 0
        this.loaded = false
        this.conflicted = false
        this.isOpen = true
        try {
            await this.loadLabels()
        } catch (error) {
            this.isOpen = false
            throw error
        }
    }

    // 加载节点标签和版本号，覆盖未保存的修改。
    async loadLabels() {
        if (this.modalLoading || !this.isOpen || !this.canEdit) {
            return
        }
        this.modalLoading = true
        try {
            const node = (await api.swarmNodeInspect(this.nodeId)).payload
            if (!node) {
                this.portal.showNotification('error', this.$t('未找到节点详情'))
                this.isOpen = false
                return
            }
            this.version = node.version
            this.originalLabels = { ...node.labels }
            this.rows = Object.entries(node.labels || {}).sort(([a], [b]) => a.localeCompare(b)).map(([key, value]) => ({ id: this.nextRowId++, key, value }))
            this.loaded = true
            this.conflicted = false
        } finally {
            this.modalLoading = false
        }
    }

    // 添加标签并聚焦输入框
    async addLabel() {
        if (this.modalLoading || !this.loaded || !this.isOpen || !this.canEdit) {
            return
        }
        this.rows.push({ id: this.nextRowId++, key: '', value: '' })
        await this.$nextTick()
        const inputs = this.formRef.querySelectorAll<HTMLInputElement>('[data-label-key]')
        inputs[inputs.length - 1]?.focus()
    }

    // 移除标签
    removeLabel(id: number) {
        if (this.modalLoading || !this.loaded || !this.isOpen || !this.canEdit) {
            return
        }
        this.rows = this.rows.filter(row => row.id !== id)
    }

    // 保存标签，并携带版本号防止覆盖并发修改。
    async handleConfirm() {
        if (this.modalLoading || !this.isOpen || this.confirmDisabled) {
            return
        }
        this.modalLoading = true
        try {
            await api.swarmNodeLabelUpdate(this.nodeId, {
                version: this.version,
                labels: Object.fromEntries(this.rows.map(row => [row.key, row.value]))
            })
            this.isOpen = false
            this.portal.showNotification('success', this.$t('节点标签已更新'))
            this.$emit('success', this.nodeId)
        } catch (error) {
            if (axios.isAxiosError(error) && error.response?.status === 409) {
                this.conflicted = true
            }
            throw error
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(NodeLabelModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('编辑节点标签')" :loading="modalLoading" :confirm-disabled="confirmDisabled" :confirm-form="formId" confirm-class="btn-blue" footer-note-tone="warning">
    <template #confirm-text>{{ $t('保存') }}</template>
    <PageState v-if="!loaded" embedded loading />
    <form v-else :id="formId" ref="formRef" class="space-y-4" @submit.prevent="handleConfirm">
      <p v-if="rows.length === 0 && !hasChanges" class="empty-note">{{ $t('暂无节点标签') }}</p>
      <div v-for="(row, index) in rows" :key="row.id" class="form-grid form-grid-sm gap-3">
        <div class="min-w-0">
          <label class="block">
            <span class="form-label">{{ $t('标签键') }} <span class="text-red-500">*</span></span>
            <input v-model="row.key" type="text" class="input font-mono" autocomplete="off" :spellcheck="false" required data-label-key :aria-invalid="!!rowErrors[index]" :aria-describedby="rowErrors[index] ? `node-label-error-${row.id}` : undefined" />
          </label>
          <p v-if="rowErrors[index]" :id="`node-label-error-${row.id}`" class="text-xs text-red-500 mt-1">{{ rowErrors[index] }}</p>
        </div>
        <div class="min-w-0">
          <label :for="`node-label-value-${row.id}`" class="form-label">{{ $t('标签值') }}</label>
          <div class="flex items-center gap-2">
            <input :id="`node-label-value-${row.id}`" v-model="row.value" type="text" class="input min-w-0 font-mono" autocomplete="off" :spellcheck="false" />
            <button type="button" class="btn-icon btn-icon-red shrink-0" :title="$t('删除标签')" :aria-label="$t('删除标签')" @click="removeLabel(row.id)"><i class="fas fa-trash"></i></button>
          </div>
        </div>
      </div>
      <div v-if="conflicted" class="flex flex-wrap items-center gap-2 text-sm text-amber-700" role="alert">
        <span class="min-w-0 flex-1 wrap-anywhere">{{ $t('节点已更新，当前修改尚未保存。重新加载将丢弃这些修改') }}</span>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="modalLoading" @click="loadLabels">{{ $t('放弃修改并重新加载') }}</button>
      </div>
      <p v-if="rows.length > 0" class="form-help">{{ $t('标签值可留空。') }} {{ $t('例如：') }}<code>region=guangzhou</code></p>
      <button type="button" class="btn-add-row" @click="addLabel"><i class="fas fa-plus"></i>{{ $t('添加标签') }}</button>
    </form>
    <template v-if="loaded" #footer-note>
      <p aria-live="polite">{{ $t('修改或删除标签可能触发服务重新调度，请确认服务的调度约束') }}</p>
      <p v-if="!conflicted && rows.length === 0 && hasChanges">{{ $t('保存后将清空节点标签') }}</p>
    </template>
  </BaseModal>
</template>
