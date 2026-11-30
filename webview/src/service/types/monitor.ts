export interface HttpMonitorValues {
    requestsPerSecond?: number
    ingressBytesPerSecond?: number
    egressBytesPerSecond?: number
    http5xxPercent?: number
    latencyMs?: number
    p95LatencyMs?: number
}

export interface HttpMonitorRecord {
    ts: number
    epoch: string
    data: HttpMonitorValues
}

export interface HttpMonitorResult {
    configured: boolean
    interval: number
    state: 'unconfigured' | 'disabled' | 'waiting' | 'warming' | 'ready' | 'partial' | 'no_metrics' | 'fetch_failed' | 'parse_failed'
    storageState: 'waiting' | 'ready' | 'failed'
    lastAttemptAt: number
    stale: boolean
    from: number
    to: number
    bucketSeconds: number
}
