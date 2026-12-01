// ─── 监控指标 ───

export type MetricsGatewayName = 'caddy' | 'apisix'
export type MetricsLocalName = 'host' | 'containers'
export type MetricsSourceName = MetricsGatewayName | MetricsLocalName

export interface MetricsCollectionStatus {
    state: 'disabled' | 'unavailable' | 'waiting' | 'ready' | 'partial' | 'no_data' | 'failed'
    storageState: 'waiting' | 'ready' | 'failed'
    lastAttemptAt: number
    lastSuccessAt: number
    lastSavedAt: number
    stale: boolean
}

export interface MetricsSourceStatus {
    name: MetricsSourceName
    configured: boolean
    available: boolean
    enabled: boolean
    enabledUnknown?: boolean
    scrapable: boolean
    url: string
    error?: string
    collection?: MetricsCollectionStatus
}
