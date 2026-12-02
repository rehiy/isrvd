// ─── 审计日志 ───

export interface AuditLog {
    timestamp: string
    username: string
    method: string
    uri: string
    body: string
    ip: string
    statusCode: number
    success: boolean
    duration: number
}

// ─── 系统配置（复用后端结构） ───

export interface ServerConfig {
    title: string
    listenAddr: string
    rootDirectory: string
    maxUploadSize: number
    allowedOrigins: string[]
    // 写入时为空表示保留原值（不通过 JSON 返回）
    jwtSecret?: string
    jwtExpiration: number
    openapi: boolean
    debug: boolean
}

export interface PasswordConfig {
    disabled: boolean
    minLength: number
}

export interface PasskeyConfig {
    enabled: boolean
    rpName: string
    rpId: string
    rpOrigins: string[]
    timeout: number
}

export interface OIDCConfig {
    enabled: boolean
    issuerUrl: string
    clientId: string
    // 写入时为空表示保留原值（不通过 JSON 返回）
    clientSecret?: string
    redirectUrl: string
    usernameClaim: string
    scopes: string[]
    // OIDC 登录按钮自定义名称，留空时使用默认文案
    loginLabel?: string
}

export interface THAConfig {
    enabled: boolean
    headerName: string
    trustedCIDRs: string[]
}

export interface CopilotConfig {
    model: string
    baseUrl: string
    // 写入时为空表示保留原值（不通过 JSON 返回）
    apiKey?: string
}

export interface WebhookConfig {
    name: string
    url: string
    template: string
}

export interface AlertRule {
    metric: string
    threshold: number
    duration: number
}

export interface FaultAlertConfig {
    containerEnabled: boolean
    cronEnabled: boolean
    certificateEnabled: boolean
    nodeEnabled: boolean
    restartThreshold: number
    restartWindow: number
    certificateDays: number
}

export interface NotifyConfig {
    webhooks: WebhookConfig[]
    rules: AlertRule[]
    events: FaultAlertConfig
}

export interface ApisixConfig {
    adminUrl: string
    // 写入时为空表示保留原值（不通过 JSON 返回）
    adminKey?: string
}

export interface CaddyConfig {
    adminUrl: string
}

export interface DockerRegistry {
    name: string
    description?: string
    url: string
    username?: string
    // 写入时为空表示保留原值（不通过 JSON 返回）
    password?: string
}

export interface DockerTLSConfig {
    enabled: boolean
    skipVerify: boolean   // 不校验服务端证书，仅用于测试环境
    ca: string            // 校验服务端证书的 CA（PEM）
    cert: string          // 客户端证书（PEM）
    // 写入时为空表示保留原值（不通过 JSON 返回）
    key?: string          // 客户端私钥（PEM）
}

export interface DockerConfig {
    host: string
    tls: DockerTLSConfig
    containerRoot: string
    registries?: DockerRegistry[]
}

export interface MonitorConfig {
    interval: number  // 采集间隔（秒），合法值：5/15/30/60；其他值均视为禁用
}

export interface MetricsConfig {
    hostEnabled: boolean
    containersEnabled: boolean
}

export interface MarketplaceConfig {
    url: string
}

export interface LinkConfig {
    label: string
    url: string
    icon?: string
}

export interface AllConfig {
    server: ServerConfig
    password: PasswordConfig
    passkey: PasskeyConfig
    oidc: OIDCConfig
    tha: THAConfig
    copilot: CopilotConfig
    notify: NotifyConfig
    apisix: ApisixConfig
    caddy: CaddyConfig
    docker: DockerConfig
    monitor: MonitorConfig
    metrics: MetricsConfig
    marketplace: MarketplaceConfig
    links: LinkConfig[]
}

export interface SystemConfigResult {
    config: AllConfig
    savedRevision?: string
    runningRevision?: string
}

export interface SystemConfigUpdateResult {
    revision: string
}

// ─── 事件与告警 ───

export type AlertState = 'open' | 'recovered' | 'closed' | 'event'
export type AlertAction = 'ack' | 'silence' | 'unsilence' | 'close'

export interface AlertEvent {
    id?: string
    alertId?: string
    source: string
    event: string
    level: string
    title: string
    message: string
    timestamp: number
    data: Record<string, unknown>
}

export interface AlertRecord {
    id: string
    key: string
    event: AlertEvent
    initialEvent?: AlertEvent
    state: AlertState
    firstSeen: number
    updatedAt: number
    count: number
    acknowledgedAt: number
    acknowledgedBy: string
    silencedUntil: number
    delivery: {
        pending: number
        unknown?: number
        succeeded: number
        failed: number
        skipped: number
        suppressed: boolean
    }
    revision: string
}
