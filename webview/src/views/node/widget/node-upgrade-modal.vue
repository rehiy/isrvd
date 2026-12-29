<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import { inspectUpgrade, runNodeUpgrade, upgradeErrorDetail } from '@/helper/upgrade'
import type { UpgradeCheck, UpgradeResult } from '@/helper/upgrade'

import BaseModal from '@/component/modal.vue'

interface UpgradeRow {
    id: string
    name: string
    current: string
    selected: boolean
    status: UpgradeCheck['status'] | UpgradeResult | 'offline' | 'checking' | 'checkFailed' | 'waiting' | 'updating' | 'verifying' | 'skipped'
    plan?: UpgradeCheck
    detail?: string
}

const labels: Record<UpgradeRow['status'], string> = {
    checking: '正在检查', offline: '离线', checkFailed: '检查失败', current: '已是最新版',
    denied: '缺少升级权限', unsupported: '无法自动更新', ready: '可更新',
    waiting: '等待更新', updating: '更新中', verifying: '等待重启并核验版本',
    done: '更新成功', changed: '版本或部署已变化', failed: '更新失败', timeout: '核验超时',
    stopped: '已停止等待', skipped: '未执行',
}

@Component({ components: { BaseModal }, expose: ['show'], emits: ['success'] })
class NodeUpgradeModal extends Vue {
    portal = usePortal()
    labels = labels
    open = false
    checking = false
    running = false
    finished = false
    binaryConfirmed = false
    rows: UpgradeRow[] = []
    singleID: string | undefined = undefined
    private request: AbortController | null = null

    get single() {
        return this.singleID !== undefined
    }

    get agents() {
        return this.rows.filter(row => row.id && row.status === 'ready')
    }

    get allAgentsSelected() {
        return this.agents.length > 0 && this.agents.every(row => row.selected)
    }

    get selected() {
        return this.rows.filter(row => row.selected)
    }

    get mixedVersions() {
        return new Set(this.selected.map(row => row.plan?.latest)).size > 1
    }

    get needsConfirmation() {
        return this.selected.some(row => !row.plan?.container)
    }

    get canStart() {
        return !this.checking && !this.running && !this.finished && !!this.selected.length && !this.mixedVersions
            && (!this.needsConfirmation || this.binaryConfirmed)
    }

    get completed() {
        return this.rows.filter(row => row.status === 'done').length
    }

    get centerUpdated() {
        return this.rows.some(row => !row.id && row.status === 'done')
    }

    badge(status: UpgradeRow['status']) {
        if (['done', 'current'].includes(status)) {
            return 'badge-success'
        }
        if (['ready', 'updating', 'verifying'].includes(status)) {
            return 'badge-primary'
        }
        return ['checking', 'waiting', 'offline', 'skipped'].includes(status) ? 'badge-muted' : 'badge-warning'
    }

    selectAgents() {
        const selected = !this.allAgentsSelected
        for (const row of this.agents) {
            row.selected = selected
        }
        this.binaryConfirmed = false
    }

    // 行入口只检查这一台，工具栏入口不预选任何机器。中控独立勾选，始终排在最后。
    async show(id?: string) {
        if (this.running) {
            return
        }
        this.request?.abort()
        const controller = new AbortController()
        this.request = controller
        this.singleID = id
        this.open = true
        this.checking = true
        this.finished = false
        this.binaryConfirmed = false
        this.rows = []
        try {
            await this.portal.nodeLoad(true)
            if (controller.signal.aborted || this.portal.nodesLoadFailed) {
                return
            }
            for (const node of this.portal.nodes) {
                if (node.id && node.status === 'active' && (!this.single || node.id === id)) {
                    this.rows.push({
                        id: node.id, name: node.name, current: node.agentVersion || '', selected: false,
                        status: node.online ? 'checking' : 'offline',
                    })
                }
            }
            if (!this.single || id === '') {
                this.rows.push({ id: '', name: this.$t('中控'), current: '', selected: false, status: 'checking' })
            }
            const pending = this.rows.filter(row => row.status === 'checking')
            let next = 0
            await Promise.all(Array.from({ length: Math.min(4, pending.length) }, async () => {
                while (!controller.signal.aborted && next < pending.length) {
                    const row = pending[next++]
                    try {
                        const plan = await inspectUpgrade(row.id, controller.signal, this.portal.hasRouteGrant)
                        row.plan = plan
                        row.current = plan.current
                        row.status = plan.status
                        row.selected = this.single && row.status === 'ready'
                    } catch (error) {
                        row.status = 'checkFailed'
                        row.detail = upgradeErrorDetail(error)
                    }
                }
            }))
        } finally {
            if (this.request === controller) {
                this.checking = false
                this.request = null
            }
        }
    }

    async start() {
        if (!this.canStart) {
            return
        }
        const controller = new AbortController()
        this.request = controller
        this.running = true
        const queue = this.selected
        for (const row of queue) {
            row.status = 'waiting'
        }
        try {
            for (const row of queue) {
                if (controller.signal.aborted || !row.plan) {
                    break
                }
                if (row.id && !this.portal.nodes.some(node => node.id === row.id && node.status === 'active' && node.online)) {
                    row.status = 'offline'
                    break
                }
                row.status = 'updating'
                try {
                    row.status = await runNodeUpgrade(row.id, row.plan, controller.signal, this.portal.hasRouteGrant, () => {
                        row.status = 'verifying'
                    })
                } catch (error) {
                    row.status = controller.signal.aborted ? 'stopped' : 'failed'
                    row.detail = upgradeErrorDetail(error)
                }
                if (row.status !== 'done') {
                    break
                }
                row.current = row.plan.latest
            }
        } finally {
            for (const row of queue) {
                if (row.status === 'waiting') {
                    row.status = 'skipped'
                }
            }
            this.finished = true
            this.running = false
            this.request = null
            if (this.open && this.completed) {
                void this.portal.nodeLoad(true)
                this.$emit('success')
            }
        }
    }

    stop() {
        this.request?.abort()
    }

    reload() {
        window.location.reload()
    }

    @Watch('portal.sessionVersion')
    close() {
        this.open = false
        this.stop()
    }

    beforeUnmount() {
        this.close()
    }
}

export default toNative(NodeUpgradeModal)
</script>

<template>
  <BaseModal
    v-model="open" :title="$t('节点更新')"
    :confirm-loading="running" :confirm-disabled="!canStart" :show-confirm="!finished" confirm-class="btn-primary"
    max-width-class="max-w-2xl" @confirm="start" @cancel="stop"
  >
    <template #header-actions>
      <button v-if="running" type="button" class="btn btn-secondary btn-sm" @click="stop">{{ $t('停止等待') }}</button>
      <button v-else-if="!centerUpdated" type="button" class="btn btn-secondary btn-square" :title="$t('重新检查')" :aria-label="$t('重新检查')" :disabled="checking" @click="show(singleID)">
        <i :class="['fas fa-rotate', { 'fa-spin': checking }]" aria-hidden="true"></i>
      </button>
    </template>
    <div v-if="!rows.length" class="empty-state" role="status">
      <span v-if="checking" class="spinner-md"></span>
      <p>{{ $t(checking ? '正在检查' : '检查失败') }}</p>
    </div>
    <div v-else class="space-y-3">
      <p v-if="!single" class="text-sm text-slate-600">{{ $t('逐台更新并核验版本，任一失败时停止。中控最后更新。') }}</p>
      <label v-if="!single && !running && !finished" class="check-label text-sm text-slate-600">
        <input type="checkbox" :checked="allAgentsSelected" :disabled="checking || !agents.length" @change="selectAgents">
        {{ $t('全选可更新的受管机') }}
      </label>
      <ol class="space-y-2" :aria-busy="checking">
        <li v-for="row in rows" :key="row.id">
          <label
            class="flex items-center gap-3 rounded-xl border px-3 py-2"
            :class="[row.selected ? 'border-primary-500 bg-primary-50' : 'border-slate-200', !running && !finished && row.status === 'ready' ? 'cursor-pointer' : '']"
          >
            <input v-model="row.selected" type="checkbox" :aria-label="row.name" :disabled="running || finished || row.status !== 'ready'" @change="binaryConfirmed = false">
            <span class="min-w-0 flex-1">
              <span class="flex min-w-0 flex-wrap items-baseline gap-x-2">
                <span class="item-title-sm" :title="row.name">{{ row.name }}</span>
                <span v-if="row.id" class="item-subtitle-mono">{{ row.id }}</span>
              </span>
              <span class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-500">
                <span class="font-mono break-all">{{ row.current || '—' }}</span>
                <template v-if="row.plan && row.current !== row.plan.latest">
                  <i class="fas fa-arrow-right text-[10px]" aria-hidden="true"></i>
                  <span class="font-mono break-all">{{ row.plan.latest }}</span>
                </template>
                <span v-if="row.plan?.status === 'ready'" class="break-all">
                  {{ row.plan.container ? 'Docker · ' + row.plan.container.name : $t('二进制') }}
                </span>
              </span>
              <span v-if="row.detail" class="mt-1 block text-xs text-amber-700 wrap-anywhere">{{ row.detail }}</span>
            </span>
            <span :class="['badge-xs max-w-1/3 text-center', badge(row.status)]" role="status">{{ $t(labels[row.status]) }}</span>
          </label>
        </li>
      </ol>
      <p v-if="mixedVersions" class="text-sm text-amber-700" role="alert">{{ $t('目标版本不同，请分批更新。') }}</p>
      <label v-if="!running && !finished && needsConfirmation" class="check-label text-sm text-slate-700">
        <input v-model="binaryConfirmed" type="checkbox">
        {{ $t('我已确认标为二进制的所选节点均为非容器安装') }}
      </label>
    </div>
    <template #footer-note>
      <p v-if="!running && !finished && selected.length" role="status">{{ $t('已选 {0} 台', selected.length) }}</p>
      <p v-if="running || finished" role="status">{{ $t('已更新 {0} / {1} 台', completed, selected.length) }}</p>
      <p v-if="!finished" class="text-amber-700">{{ $t('更新会重启服务。停止等待或离开页面将中止队列，已提交的更新仍会继续。') }}</p>
      <p v-else-if="completed !== selected.length" class="text-amber-700">{{ $t('队列已停止，请核实当前版本后重新检查。') }}</p>
      <button v-if="centerUpdated" class="btn btn-primary btn-sm mt-2" type="button" @click="reload">{{ $t('刷新页面') }}</button>
    </template>
    <template #cancel-text>{{ $t(finished ? '关闭' : '取消') }}</template>
    <template #confirm-text>{{ $t('更新所选节点') }}</template>
  </BaseModal>
</template>
