import type { HttpMonitorRecord, HttpMonitorResult, HttpMonitorValues } from './monitor'

export interface ApisixMonitorValues extends HttpMonitorValues {
    activeConnections?: number
    etcdReachable?: number
    healthyUpstreams?: number
    unhealthyUpstreams?: number
}

export interface ApisixMonitorRecord extends HttpMonitorRecord {
    data: ApisixMonitorValues
}

export interface ApisixMonitorResult extends HttpMonitorResult {
    latest?: ApisixMonitorRecord
    records: ApisixMonitorRecord[]
}

// ─── Apisix 相关 ───

// ==================== 公共类型 ====================

export type ApisixRouteUpstreamMode = 'none' | 'nodes' | 'upstream_id'

export type ApisixUpstreamType = 'roundrobin' | 'chash' | 'ewma' | 'least_conn'

export type ApisixUpstreamScheme = 'http' | 'https'

export type ApisixUpstreamPassHost = 'pass' | 'node' | 'rewrite'

export type ApisixUpstreamHashOn = 'vars' | 'header' | 'cookie' | 'consumer' | 'vars_combinations'

export interface ApisixUpstreamNode {
    host?: string
    port?: number | string
    weight?: number
}

export interface ApisixUpstreamConfig {
    type?: ApisixUpstreamType | string
    nodes?: ApisixUpstreamNode[] | Record<string, number>
    hash_on?: ApisixUpstreamHashOn
    key?: string
    scheme?: ApisixUpstreamScheme | string
    pass_host?: ApisixUpstreamPassHost
    upstream_host?: string
    timeout?: ApisixRouteTimeout
    [key: string]: unknown
}

export interface ApisixRouteTimeout {
    connect?: number
    send?: number
    read?: number
}

export interface ApisixRouteUpstreamFormNode {
    host: string
    port: string
    weight: number
}

// ==================== Route ====================

export interface ApisixRoute {
    id?: string
    name: string
    uri?: string
    uris?: string[]
    host?: string
    hosts?: string[]
    desc?: string
    status: number
    priority: number
    enable_websocket: boolean
    plugin_config_id?: string
    upstream_id?: string
    upstream?: ApisixUpstreamConfig
    plugins?: Record<string, unknown>
    timeout?: ApisixRouteTimeout
    consumers?: string[]
    create_time?: number
    update_time?: number
}

// ==================== Consumer ====================

export interface ApisixConsumer {
    username: string
    desc: string
    plugins?: Record<string, unknown>
    create_time: number
    update_time?: number
}

export interface ApisixConsumerCreate {
    username: string
    desc?: string
    plugins?: Record<string, unknown>
}

export interface ApisixConsumerUpdate {
    desc?: string
    plugins?: Record<string, unknown>
}

// ==================== PluginConfig ====================

export interface ApisixPluginConfig {
    id?: string
    desc: string
    plugins?: Record<string, unknown>
    create_time: number
    update_time?: number
}

export interface ApisixPluginConfigUpsert {
    desc?: string
    plugins?: Record<string, unknown>
}

// ==================== Upstream ====================

export interface ApisixUpstream {
    id?: string
    name: string
    desc?: string
    type: ApisixUpstreamType | string
    nodes?: ApisixUpstreamNode[] | Record<string, number>
    hash_on?: ApisixUpstreamHashOn
    key?: string
    scheme?: string
    pass_host?: ApisixUpstreamPassHost
    upstream_host?: string
    retries?: number
    retry_timeout?: number
    timeout?: ApisixRouteTimeout
    create_time?: number
    update_time?: number
    [key: string]: unknown
}

export type ApisixUpstreamCreate = ApisixUpstream

export type ApisixUpstreamUpdate = ApisixUpstream

// ==================== SSL ====================

export interface ApisixSSL {
    id?: string
    snis: string[]
    cert?: string
    key?: string
    status?: number
    create_time?: number
    update_time?: number
}

export type ApisixSSLCreate = ApisixSSL

export type ApisixSSLUpdate = ApisixSSL

// ==================== Whitelist ====================

export interface ApisixKeyAuthConfig {
    header: string
    query?: string
    hide_credentials?: boolean
}

export interface ApisixWhitelistCreate {
    route_id: string
    consumers: string[]
    key_auth: ApisixKeyAuthConfig
}

export interface ApisixWhitelistUserCreate {
    route_id: string
    username: string
    key: string
    key_auth: ApisixKeyAuthConfig
}

// ==================== 概览统计 ====================

export interface ApisixInfo {
    routes: number
    consumers: number
    upstreams: number
    pluginConfigs: number
    ssl: number
    routesEnabled: number
    routesDisabled: number
    sslEnabled: number
    routesWithInlineUpstream: number
    [key: string]: number
}
