import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import api from '@/service/api'
import type { ComposeDeployResult, SwarmDeploymentService, SwarmDeploymentStatus } from '@/service/types'

import { useLocaleStore } from './locale'

const interval = 3000
const observationWindow = 5 * 60 * 1000
const parallel = 4
const pending: SwarmDeploymentStatus = { state: 'submitted', running: 0, desired: 0 }
const unavailable: SwarmDeploymentStatus = { state: 'unknown', reason: 'unavailable', running: 0, desired: 0 }

type Submission = { services: SwarmDeploymentService[] }
type Scope = { serviceId?: string }
type State = SwarmDeploymentStatus['state']

export const useSwarmDeploymentStore = defineStore('swarm-deployment', () => {
    const locale = useLocaleStore()
    const latest = shallowRef<Submission | null>(null)
    const statuses = ref<Record<string, SwarmDeploymentStatus>>({})
    const stopped = ref(false)

    let scope: Scope | undefined
    let request: AbortController | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    let until = 0

    function record(result?: ComposeDeployResult) {
        reset()
        latest.value = { services: result?.deployment?.services || [] }
        until = Date.now() + observationWindow
        void refresh()
    }

    function reset() {
        cancel()
        latest.value = null
        statuses.value = {}
        stopped.value = false
        until = 0
    }

    function detailTarget(canRead: boolean, canList: boolean) {
        const services = latest.value?.services || []
        return canRead && (services.length === 1 || !canList) ? services[0]?.id : undefined
    }

    function statusFor(id: string) {
        if (!latest.value?.services.some(service => service.id === id)) return undefined
        const status = statuses.value[id] || pending
        return stopped.value && (status.state === 'submitted' || status.state === 'rolling') ? unavailable : status
    }

    function cancel() {
        clearTimeout(timer)
        request?.abort()
        request = undefined
    }

    function observe(serviceId?: string) {
        cancel()
        const current = { serviceId }
        scope = current
        void refresh()
        return () => {
            if (scope !== current) return
            cancel()
            scope = undefined
        }
    }

    function terminal(status?: SwarmDeploymentStatus) {
        return status?.state === 'succeeded' ||
            status?.state === 'failed' && status.reason !== 'task' ||
            status?.reason === 'superseded'
    }

    async function refresh(manual = false) {
        const currentScope = scope
        const submission = latest.value
        if (!currentScope || !submission || request) return
        clearTimeout(timer)
        if (manual) until = Date.now() + observationWindow
        const services = submission.services.filter(service => !currentScope.serviceId || service.id === currentScope.serviceId)
        const active = services.filter(({ id }) => manual || !terminal(statuses.value[id]))
        if (!active.length) return
        stopped.value = false

        const controller = new AbortController()
        request = controller
        const isCurrent = () => !controller.signal.aborted && latest.value === submission && scope === currentScope
        try {
            for (let start = 0; start < active.length && isCurrent(); start += parallel) {
                await Promise.all(active.slice(start, start + parallel).map(async service => {
                    let status = unavailable
                    try {
                        const result = await api.swarmServiceInspect(service.id, service, controller.signal)
                        status = result.payload?.deployment || unavailable
                    } catch {
                        // The existing status field displays the error, without a polling toast.
                    }
                    if (isCurrent()) statuses.value[service.id] = status
                }))
            }
        } finally {
            if (request === controller) {
                request = undefined
                if (isCurrent() && services.some(({ id }) => !terminal(statuses.value[id]))) {
                    if (Date.now() < until) timer = setTimeout(() => void refresh(), interval)
                    else stopped.value = true
                }
            }
        }
    }

    function label(state: State) {
        switch (state) {
            case 'submitted': return locale.t('已提交')
            case 'rolling': return locale.t('滚动中')
            case 'succeeded': return locale.t('成功')
            case 'failed': return locale.t('失败')
            case 'unknown': return locale.t('结果未确认')
        }
    }

    function tone(state: State) {
        switch (state) {
            case 'succeeded': return 'text-emerald-600 font-medium'
            case 'failed': return 'text-red-500 font-medium'
            case 'rolling': return 'text-amber-600 font-medium'
            default: return 'text-slate-500'
        }
    }

    function reason(status: SwarmDeploymentStatus) {
        switch (status.reason) {
            case 'paused': return locale.t('Swarm 已暂停更新')
            case 'rollback': return locale.t('Swarm 已触发回滚')
            case 'task': return locale.t('任务启动失败，Swarm 可能会重试')
            case 'superseded': return locale.t('该服务已被其他变更覆盖')
            case 'missing': return locale.t('未找到服务')
            case 'unavailable': return locale.t('暂时无法读取部署结果')
            default: return ''
        }
    }

    return { latest, stopped, record, reset, detailTarget, statusFor, observe, refresh, label, tone, reason }
})
