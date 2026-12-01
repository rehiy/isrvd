import type { AuthInfo } from './account'
import type { LinkConfig } from './system'

// ─── 启动聚合 ───

export interface BootstrapConfig {
    title: string
    maxUploadSize: number
    maxEditSize: number
    marketplaceUrl: string
    openapiEnabled: boolean
    links: LinkConfig[]
}

export interface BootstrapData {
    auth: AuthInfo
    probe?: SystemProbe
    config?: BootstrapConfig
}

// ─── 系统探测 ───

export interface SystemVersionInfo {
    current: string
    latest: string
    hasUpdate: boolean
    release: string
    updaterImage: string
}

export interface SystemProbe {
    copilot: boolean
    apisix: boolean
    caddy: boolean
    apisixMonitor?: boolean
    caddyMonitor?: boolean
    docker: boolean
    swarm: boolean
    compose: boolean
    node: boolean // 多节点管理是否启用（仅中控模式）
}
