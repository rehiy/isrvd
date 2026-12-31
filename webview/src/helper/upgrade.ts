import { isAxiosError } from 'axios'

import api, { isUpgradeDisconnect, isSubmitDisconnect } from '@/service/api'
import type { DockerContainerCreate } from '@/service/types'

// 升级容器使用的镜像
const updaterImage = 'rehiy/docker-updater:latest'
// 中国大陆使用的升级镜像
const updaterImageCN = 'docker.cnb.cool/rehiy/docker-updater:latest'

// 构造用于升级指定容器的一次性更新器容器配置。
export function updaterSpec(name: string, image?: string, autoRemove = true): DockerContainerCreate {
    return {
        image: image || updaterImage,
        name: 'auto-update-' + Date.now(),
        autoRemove,
        volumes: [
            { type: 'bind', hostPath: '/var/run/docker.sock', containerPath: '/var/run/docker.sock', readOnly: false },
        ],
        cmd: [name],
    }
}

export interface UpgradeCheck {
    current: string
    latest: string
    status: 'ready' | 'current' | 'denied' | 'unsupported'
    container?: { id: string; name: string; image: string }
}

// 提取升级失败的 HTTP 状态和简短原因，非 HTTP 错误返回空。
export function upgradeErrorDetail(error: unknown): string {
    if (!isAxiosError<{ message?: string }>(error) || !error.response) {
        return ''
    }
    const message = error.response.data?.message
    const reason = typeof message === 'string' ? message.trim().slice(0, 180) : ''
    return ['HTTP ' + error.response.status, reason].filter(Boolean).join(' · ')
}

// 去除版本号前缀 v
const versionNumber = (version: string) => version.trim().replace(/^v/, '')

// 每次只读取指定目标的部署信息。Docker 探活成功时必须完成自身容器检查，查询失败不能改走二进制。
export async function inspectUpgrade(id: string, signal: AbortSignal, hasRouteGrant: (key: string) => boolean): Promise<UpgradeCheck> {
    const { payload: version, success } = await api.overviewVersion(signal, id)
    if (!success || !version?.current || !version.latest) {
        throw new Error('missing version')
    }
    const current = versionNumber(version.current)
    const latest = versionNumber(version.latest)
    if (!current || !latest) {
        throw new Error('invalid version')
    }
    if (version.hasUpdate !== true || current === latest) {
        return { current, latest, status: current === latest ? 'current' : 'unsupported' }
    }

    const bootstrap = await api.nodeUpgradeProbe(id, signal)
    const docker = bootstrap.payload?.probe?.docker
    if (!bootstrap.success || typeof docker !== 'boolean') {
        throw new Error('missing probe')
    }
    if (docker) {
        if (!hasRouteGrant('GET /api/docker/containers')) {
            return { current, latest, status: 'denied' }
        }
        const list = await api.nodeContainerList(id, signal)
        if (!list.success || !Array.isArray(list.payload)) {
            throw new Error('missing container list')
        }
        const matches = list.payload.filter(item => item.isSelf === true)
        const self = matches[0]
        if (self) {
            if (!hasRouteGrant('POST /api/docker/container')) {
                return { current, latest, status: 'denied' }
            }
            // 更新容器会挂载本机 Docker socket，仅允许现有两种官方更新镜像。
            const image = version.updaterImage || updaterImage
            const validName = typeof self.name === 'string' && /^[a-zA-Z0-9][a-zA-Z0-9_.-]*$/.test(self.name)
            const validID = typeof self.id === 'string' && /^(?:[0-9a-f]{12}|[0-9a-f]{64})$/.test(self.id)
            if (matches.length !== 1 || self.isSwarm || !validName || !validID || ![updaterImage, updaterImageCN].includes(image)) {
                return { current, latest, status: 'unsupported' }
            }
            return { current, latest, status: 'ready', container: { id: self.id, name: self.name, image } }
        }
    }
    return { current, latest, status: hasRouteGrant('POST /api/overview/upgrade') ? 'ready' : 'denied' }
}

export type UpgradeResult = 'done' | 'changed' | 'failed' | 'timeout' | 'stopped'

// 逐台执行时再次检查，避免等待期间目标被重建或新版本发生变化。中断后只读版本，不重发写请求。
export async function runNodeUpgrade(id: string, plan: UpgradeCheck, signal: AbortSignal,
    hasRouteGrant: (key: string) => boolean, onSubmitted: () => void): Promise<UpgradeResult> {
    if (signal.aborted) {
        return 'stopped'
    }
    const check = await inspectUpgrade(id, signal, hasRouteGrant)
    if (signal.aborted) {
        return 'stopped'
    }
    if (check.current === plan.latest && check.status === 'current') {
        return 'done'
    }
    if (plan.status !== 'ready' || check.status !== 'ready' || check.current !== plan.current || check.latest !== plan.latest
        || check.container?.id !== plan.container?.id || check.container?.name !== plan.container?.name
        || check.container?.image !== plan.container?.image) {
        return 'changed'
    }
    const container = check.container
    try {
        // 同一目标用固定的临时容器名，让 Docker 拒绝多个页面同时启动更新器。
        const result = container
            ? await api.dockerContainerCreate({
                ...updaterSpec(container.name, container.image), name: 'isrvd-upgrade-' + container.id.slice(0, 12),
            }, signal, true, id)
            : await api.overviewUpgrade(signal, id)
        if (!result.success) {
            return 'failed'
        }
    } catch (error) {
        if (!isSubmitDisconnect(error)) {
            throw error
        }
    }

    if (signal.aborted) {
        return 'stopped'
    }
    onSubmitted()
    const deadline = Date.now() + 300_000
    while (!signal.aborted && Date.now() < deadline) {
        await pollDelay(signal, Math.min(3000, deadline - Date.now()))
        if (signal.aborted || Date.now() >= deadline) {
            break
        }
        try {
            const result = await api.overviewCurrentVersion(signal, deadline, id)
            if (signal.aborted) {
                return 'stopped'
            }
            if (!result.success || !result.payload?.current) {
                return 'failed'
            }
            const current = versionNumber(result.payload.current)
            if (current === plan.latest) {
                return 'done'
            }
            if (current !== plan.current) {
                return 'changed'
            }
        } catch (error) {
            if (!isUpgradeDisconnect(error)) {
                throw error
            }
        }
    }
    return signal.aborted ? 'stopped' : 'timeout'
}

// ─── 辅助函数 ───

// 等待指定时长，取消时立即结束。
function pollDelay(signal: AbortSignal, milliseconds: number) {
    return new Promise<void>(resolve => {
        const finish = () => {
            clearTimeout(timer)
            signal.removeEventListener('abort', finish)
            resolve()
        }
        const timer = setTimeout(finish, milliseconds)
        signal.addEventListener('abort', finish, { once: true })
    })
}
