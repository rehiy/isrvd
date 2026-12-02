<script lang="ts">
import { Component, Vue, Watch, toNative } from 'vue-facing-decorator'

import { usePortal, useSwarmDeploymentStore } from '@/stores'

import api from '@/service/api'
import type { SwarmDeploymentStatus } from '@/service/types'

const interval = 3000
const observationWindow = 5 * 60 * 1000
const parallel = 4

type State = SwarmDeploymentStatus['state']

@Component({})
class DeploymentStatus extends Vue {
    portal = usePortal()
    deployment = useSwarmDeploymentStore()

    statusByID: Record<string, SwarmDeploymentStatus> = {}
    stopped = false
    checking = false

    private timer?: ReturnType<typeof setTimeout>
    private request?: AbortController
    private until = 0

    get submission() {
        const latest = this.deployment.latest
        return latest?.session === this.portal.sessionVersion ? latest : null
    }

    get canRead() {
        return this.portal.hasPerm('GET /api/swarm/service/:id')
    }

    get state(): State {
        const services = this.submission?.services || []
        if (!services.length) return 'succeeded'
        if (!this.canRead) return 'submitted'
        const states = services.map(({ id }) => this.statusByID[id]?.state || 'submitted')
        if (states.includes('failed')) return 'failed'
        if (states.includes('unknown')) return 'unknown'
        if (states.every(state => state === 'succeeded')) return 'succeeded'
        if (this.stopped) return 'unknown'
        if (states.every(state => state === 'submitted')) return 'submitted'
        return 'rolling'
    }

    label(state: State) {
        switch (state) {
            case 'submitted': return this.$t('已提交')
            case 'rolling': return this.$t('滚动中')
            case 'succeeded': return this.$t('成功')
            case 'failed': return this.$t('失败')
            case 'unknown': return this.$t('结果未确认')
        }
    }

    tone(state: State) {
        switch (state) {
            case 'succeeded': return 'bg-emerald-50 text-emerald-700'
            case 'failed': return 'bg-red-50 text-red-700'
            case 'rolling': return 'bg-blue-50 text-blue-700'
            default: return 'bg-slate-100 text-slate-600'
        }
    }

    reason(status?: SwarmDeploymentStatus) {
        switch (status?.reason) {
            case 'paused': return this.$t('Swarm 已暂停更新')
            case 'rollback': return this.$t('Swarm 已触发回滚')
            case 'task': return this.$t('任务启动失败，Swarm 可能会重试')
            case 'superseded': return this.$t('该服务已被其他变更覆盖')
            case 'missing': return this.$t('未找到服务')
            case 'unavailable': return this.$t('暂时无法读取部署结果')
            default: return ''
        }
    }

    terminal(status?: SwarmDeploymentStatus) {
        return status?.state === 'succeeded' ||
            status?.state === 'failed' && status.reason !== 'task' ||
            status?.reason === 'superseded'
    }

    mounted() {
        this.reset()
    }

    beforeUnmount() {
        this.cancel()
    }

    @Watch('submission')
    @Watch('canRead')
    reset() {
        this.cancel()
        this.statusByID = {}
        this.stopped = false
        this.until = (this.submission?.at || Date.now()) + observationWindow
        void this.refresh()
    }

    cancel() {
        clearTimeout(this.timer)
        this.request?.abort()
        this.request = undefined
        this.checking = false
    }

    async refresh(manual = false) {
        const submission = this.submission
        if (!submission || !this.canRead || this.request) return
        clearTimeout(this.timer)
        if (manual) this.until = Date.now() + observationWindow
        const pending = submission.services.filter(({ id }) => manual || !this.terminal(this.statusByID[id]))
        if (!pending.length) return

        const request = new AbortController()
        this.request = request
        this.checking = true
        this.stopped = false
        const isCurrent = () => !request.signal.aborted && this.submission === submission && this.canRead
        const unavailable = { state: 'unknown', reason: 'unavailable', desired: 0, running: 0 } as const
        try {
            for (let start = 0; start < pending.length && isCurrent(); start += parallel) {
                await Promise.all(pending.slice(start, start + parallel).map(async service => {
                    let status: SwarmDeploymentStatus = unavailable
                    try {
                        const response = await api.swarmServiceInspect(service.id, service, request.signal)
                        status = response.payload?.deployment || unavailable
                    } catch {
                        // Inline status is enough; polling must not emit error toasts.
                    }
                    if (isCurrent()) this.statusByID[service.id] = status
                }))
            }
        } finally {
            if (this.request === request) {
                this.request = undefined
                this.checking = false
                if (isCurrent() && submission.services.some(({ id }) => !this.terminal(this.statusByID[id]))) {
                    if (Date.now() < this.until) {
                        this.timer = setTimeout(() => void this.refresh(), interval)
                    } else {
                        this.stopped = true
                    }
                }
            }
        }
    }
}

export default toNative(DeploymentStatus)
</script>

<template>
  <section v-if="submission" class="card mb-4" aria-live="polite">
    <div class="card-body">
      <div class="flex flex-wrap items-center gap-2">
        <h2 class="font-semibold text-slate-800">{{ $t('最近一次 Swarm 部署') }} · {{ submission.projectName }}</h2>
        <span v-if="submission.services.length" class="badge-sm" :class="tone(state)">{{ label(state) }}</span>
        <button v-if="canRead && submission.services.length" type="button" class="btn btn-secondary ml-auto" :disabled="checking" @click="refresh(true)">
          <i :class="checking ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'"></i>{{ $t('刷新') }}
        </button>
      </div>
      <p v-if="!submission.services.length" class="form-help">{{ $t('本次没有需要观察的服务变更') }}</p>
      <p v-else-if="!canRead" class="form-help">{{ $t('当前账号无权查看 Swarm 部署结果') }}</p>
      <template v-else>
        <p class="form-help">{{ $t('结果依据 Swarm 调度状态，不代表应用健康检查通过') }}</p>
        <ul class="mt-2 space-y-1">
          <li v-for="service in submission.services" :key="service.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
            <span class="font-medium break-all">{{ service.name }}</span>
            <span class="badge-sm" :class="tone(statusByID[service.id]?.state || 'submitted')">{{ label(statusByID[service.id]?.state || 'submitted') }}</span>
            <span v-if="statusByID[service.id] && statusByID[service.id].state !== 'unknown'" class="text-slate-600">{{ $t('运行任务 {0}/{1}', statusByID[service.id].running, statusByID[service.id].desired) }}</span>
            <span v-if="reason(statusByID[service.id])" class="text-slate-600">{{ reason(statusByID[service.id]) }}</span>
          </li>
        </ul>
        <p v-if="stopped" class="form-help">{{ $t('已停止自动刷新，可手动查询最新结果') }}</p>
      </template>
    </div>
  </section>
</template>
