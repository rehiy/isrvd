import { isAxiosError, isCancel } from 'axios'

import { nodePath, validNodeID } from '@/helper/node'

import { http, httpBlob, absUrl } from './client'
import type {
    // Overview
    BootstrapData,
    SystemVersionInfo,
    // Monitor
    MonitorHostRecord,
    MonitorContainerRecord,
    ContainerSnapshotResult,
    // Local
    SystemProcessList,
    // System
    AllConfig,
    AuditLog,
    SystemConfigResult,
    SystemConfigUpdateResult,
    // Account
    AuthLogin,
    AuthLoginResult,
    OIDCExchange,
    MemberInfo,
    MemberUpsert,
    Route,
    ApiTokenCreate,
    ApiTokenResult,
    ChangePassword,
    TOTPBeginResult,
    TOTPVerify,
    TwoFactorStatus,
    // Passkey
    PasskeyBeginLoginData,
    PasskeyBeginData,
    PasskeyCredentialCreationOptionsJSON,
    PasskeyCredentialRequestOptionsJSON,
    PasskeyLoginCredential,
    PasskeyLoginResult,
    PasskeyRegisterCredential,
    PasskeyCredential,
    // Filer
    FilerList,
    FilerRead,
    // APISIX
    ApisixRoute,
    ApisixConsumer,
    ApisixConsumerCreate,
    ApisixConsumerUpdate,
    ApisixPluginConfig,
    ApisixPluginConfigUpsert,
    ApisixUpstream,
    ApisixUpstreamCreate,
    ApisixUpstreamUpdate,
    ApisixSSL,
    ApisixSSLCreate,
    ApisixSSLUpdate,
    ApisixWhitelistCreate,
    ApisixWhitelistUserCreate,
    // Caddy
    CaddyInfo,
    CaddyGlobal,
    CaddyRoutePlacement,
    CaddyRouteSnapshot,
    CaddyServerCreate,
    CaddyServerDetail,
    CaddyServerInfo,
    CaddyServerUpdate,
    CaddyRouteUpsert,
    CaddyCert,
    CaddyBasicAuthRoute,
    CaddyBasicAuthSnapshot,
    CaddyBasicAuthUserCreate,
    CaddyBasicAuthConfigUpdate,
    // Docker
    DockerInfo,
    ContainerFileInfo,
    DockerContainerInfo,
    DockerContainerStats,
    DockerContainerCreate,
    DockerContainerCreateResult,
    DockerContainerDetail,
    DockerContainerCompose,
    DockerImageInfo,
    DockerImageDetail,
    DockerImageSearchResult,
    DockerImagePrune,
    DockerImagePruneResult,
    DockerNetworkInfo,
    DockerNetworkDetail,
    DockerNetworkCreate,
    DockerVolumeInfo,
    DockerVolumeDetail,
    DockerVolumeCreate,
    DockerRegistryInfo,
    DockerRegistryUpsert,
    // Swarm
    SwarmInfo,
    SwarmResourcesResult,
    SwarmNodeInfo,
    SwarmNodeDetail,
    SwarmNodeLabelUpdate,
    SwarmServiceInfo,
    SwarmServiceDetail,
    SwarmTask,
    SwarmServiceCreate,
    SwarmServiceCompose,
    // Compose
    ComposeConfigDetail,
    ComposeDeployTarget,
    ComposeHistoryInfo,
    ComposeDeployResult,
    ComposeDeploy,
    ComposeRedeploy,
    // Metrics
    MetricsGatewayName,
    MetricsSourceStatus,
    ApisixMonitorResult,
    CaddyMonitorResult,
    // Cron
    CronJob,
    CronJobCreate,
    CronJobUpdate,
    CronJobList,
    CronJobLogList,
    CronTypeInfo,
    // 远程管理
    RemoteCredentialInfo,
    RemoteCredentialUpsert,
    RemoteHostInfo,
    RemoteHostUpsert,
    SFTPListResult,
    SFTPRename,
    SFTPMkdir,
    SFTPChmod,
    SFTPWrite,
    // Node
    NodeInfo,
    NodeUpdate,
    NodePortMapUpdate,
    NodeCreate,
    NodeCreateResult,
} from './types'

// 监控查询的超时（毫秒）
const MONITOR_TIMEOUT = 5_000
// 配置重载期间网关可能返回的状态码
const CONFIG_RELOAD_STATUSES = [502, 503]
// 读取 Compose 配置的错误由页面显示，仅登录失效使用全局提示
const composeReadErrors = { silentError: (error: unknown) => !isAxiosError(error) || error.response?.status !== 401 }

// 升级列表逐行显示错误。未指定目标时沿用概览页的当前视角和全局提示。
function upgradeTarget(nodeId?: string) {
    if (nodeId === undefined) {
        return {}
    }
    if (nodeId !== '' && !validNodeID(nodeId)) {
        throw new Error('Invalid upgrade target')
    }
    return { baseURL: nodePath(nodeId) + 'api/', inlineErrors: true }
}

// 上传到容器或远程主机的请求选项，附带进度回调
const remoteUploadOptions = (onProgress?: (percent: number) => void) => ({
    headers: { 'Content-Type': 'multipart/form-data' },
    onUploadProgress: onProgress && (({ loaded, total }: { loaded: number; total?: number }) => {
        if (total) {
            onProgress(Math.floor((loaded / total) * 100))
        }
    }),
})

// 从容器或远程主机下载的请求选项，附带进度回调
const remoteDownloadOptions = (onProgress?: (percent: number) => void) => ({
    onDownloadProgress: onProgress && (({ loaded, total }: { loaded: number; total?: number }) => {
        if (total) {
            onProgress(Math.round((loaded / total) * 100))
        }
    }),
})

// 判断错误是否由配置重载引起
export const isConfigReloadError = (error: unknown) => {
    const status = isAxiosError(error) ? error.response?.status : undefined
    return status !== undefined && CONFIG_RELOAD_STATUSES.includes(status)
}

// 判断错误是否因升级重启导致连接中断
export const isUpgradeDisconnect = (error: unknown): boolean => {
    if (!isAxiosError<{ success?: boolean }>(error) || isCancel(error)) {
        return false
    }
    const response = error.response
    if (!response) {
        return !!error.request || ['ERR_NETWORK', 'ECONNABORTED', 'ETIMEDOUT'].includes(error.code ?? '')
    }
    return [502, 503, 504, 524].includes(response.status)
}

// 判断提交升级时连接是否中断，排除后端明确拒绝的情况
export const isSubmitDisconnect = (error: unknown): boolean => {
    const response = isAxiosError<{ success?: boolean }>(error) ? error.response : undefined
    const rejected = response && [502, 503].includes(response.status) && response.data?.success === false
    return !rejected && isUpgradeDisconnect(error)
}

// API 服务类，统一管理所有 API 请求
class ApiService {
    // ==================== Overview 系统概览 ====================

    // 获取启动数据
    overviewBootstrap(afterConfigSave = false) {
        return http.get<BootstrapData>('overview/bootstrap', afterConfigSave
            ? { headers: { 'Cache-Control': 'no-cache' }, signal: AbortSignal.timeout(15_000) }
            : { timeout: 10_000 })
    }

    // 获取版本信息
    overviewVersion(signal?: AbortSignal, nodeId?: string) {
        return http.get<SystemVersionInfo>('overview/version', { timeout: 35_000, signal, ...upgradeTarget(nodeId) })
    }

    // 只查询当前版本，不检查更新
    overviewCurrentVersion(signal: AbortSignal, deadline?: number, nodeId?: string) {
        const timeout = deadline === undefined ? 10_000 : Math.min(10_000, Math.max(1, deadline - Date.now()))
        return http.get<SystemVersionInfo>('overview/version', {
            params: { current: 1 }, timeout, signal, ...upgradeTarget(nodeId),
            silentError: deadline === undefined ? undefined : isUpgradeDisconnect,
        })
    }

    // 升级程序至最新版本
    overviewUpgrade(signal: AbortSignal, nodeId?: string) {
        return http.post('overview/upgrade', {}, {
            timeout: 10_000,
            signal,
            ...upgradeTarget(nodeId),
            silentError: isSubmitDisconnect,
        })
    }

    // ==================== System 系统相关 ====================

    // 查询已保存的系统配置；重载期间可忽略暂时的错误
    systemConfig(signal?: AbortSignal, duringReload = false) {
        return http.get<AllConfig | SystemConfigResult>('system/config', {
            params: { stored: true }, signal, silentError: duringReload ? isConfigReloadError : undefined,
        })
    }

    // 保存系统配置
    systemConfigUpdate(data: Partial<AllConfig> & { baseRevision?: string }) {
        return http.put<SystemConfigUpdateResult>('system/config', data)
    }

    // 查询操作审计日志
    systemAuditLogList(params?: { username?: string; limit?: number }) {
        return http.get<AuditLog[]>('system/audit/logs', { params })
    }

    // ==================== Copilot 接口目录 ====================

    // 查阅接口目录
    copilotCatalog(params?: { tag?: string; q?: string; path?: string; method?: string }, signal?: AbortSignal) {
        return http.get('copilot/catalog', { params, signal, inlineErrors: true })
    }

    // 执行 AI 助手发起的接口调用
    copilotOperationRun(method: 'get' | 'delete' | 'put' | 'patch' | 'post', path: string, query: Record<string, unknown>, body: unknown, signal: AbortSignal) {
        const config = { params: query, signal, inlineErrors: true }
        if (method === 'get' || method === 'delete') {
            return http[method](path, config)
        }
        return http[method](path, body ?? {}, config)
    }

    // ==================== Account 账户相关 ====================

    // 账号密码登录
    accountLogin(data: AuthLogin) {
        return http.post<AuthLoginResult>('account/login', data)
    }

    // 交换 OIDC 登录码
    accountOIDCExchange(data: OIDCExchange) {
        return http.post<AuthLoginResult>('account/oidc/exchange', data)
    }

    // 查询路由权限列表
    accountRouteList(inlineErrors = false) {
        return http.get<Route[]>('account/routes', inlineErrors ? { inlineErrors, timeout: 5_000 } : undefined)
    }

    // 查询成员列表
    accountMemberList() {
        return http.get<MemberInfo[]>('account/members')
    }

    // 创建成员
    accountMemberCreate(data: MemberUpsert) {
        return http.post<void>('account/member', data)
    }

    // 更新成员
    accountMemberUpdate(username: string, data: MemberUpsert) {
        return http.put<void>(`account/member/${encodeURIComponent(username)}`, data)
    }

    // 删除成员
    accountMemberDelete(username: string) {
        return http.delete<void>(`account/member/${encodeURIComponent(username)}`)
    }

    // 创建 API 令牌
    accountTokenCreate(data: ApiTokenCreate) {
        return http.post<ApiTokenResult>('account/token', data)
    }

    // 修改当前用户密码
    accountPasswordChange(data: ChangePassword) {
        return http.put<void>('account/password', data)
    }

    // 查询二次验证状态
    accountTwoFactorStatus() {
        return http.get<TwoFactorStatus>('account/2fa/status')
    }

    // 开始绑定 TOTP 二次验证
    accountTOTPBegin() {
        return http.post<TOTPBeginResult>('account/2fa/totp/begin', {})
    }

    // 启用 TOTP 二次验证
    accountTOTPEnable(data: TOTPVerify) {
        return http.post<void>('account/2fa/totp/enable', data)
    }

    // 禁用 TOTP 二次验证
    accountTOTPDisable(data: TOTPVerify) {
        return http.post<void>('account/2fa/totp/disable', data)
    }

    // ==================== Passkey 认证相关 ====================

    // 开始 Passkey 绑定
    accountPasskeyRegisterBegin(data: { displayName?: string } = {}) {
        return http.post<PasskeyBeginData<PasskeyCredentialCreationOptionsJSON>>(
            'account/passkey/register/begin',
            data,
        )
    }

    // 完成 Passkey 绑定
    accountPasskeyRegisterFinish(sessionId: string, credential: PasskeyRegisterCredential) {
        return http.post<void>(`account/passkey/register/finish?sessionId=${encodeURIComponent(sessionId)}`, credential)
    }

    // 开始 Passkey 登录
    accountPasskeyLoginBegin(data: PasskeyBeginLoginData) {
        return http.post<PasskeyBeginData<PasskeyCredentialRequestOptionsJSON>>(
            'account/passkey/login/begin',
            data,
        )
    }

    // 完成 Passkey 登录
    accountPasskeyLoginFinish(sessionId: string, credential: PasskeyLoginCredential) {
        return http.post<PasskeyLoginResult>(`account/passkey/login/finish?sessionId=${encodeURIComponent(sessionId)}`, credential)
    }

    // 查询 Passkey 凭证列表
    accountPasskeyList() {
        return http.get<PasskeyCredential[]>('account/passkey/credentials')
    }

    // 重命名 Passkey 凭证
    accountPasskeyRename(credentialId: string, displayName: string) {
        return http.put<void>(`account/passkey/credential/${credentialId}`, { displayName })
    }

    // 删除 Passkey 凭证
    accountPasskeyDelete(credentialId: string) {
        return http.delete<void>(`account/passkey/credential/${credentialId}`)
    }

    // ==================== Filer 文件管理相关 ====================

    // 查询目录文件列表
    filerList(path: string) {
        return http.get<FilerList>('filer/files', { params: { path } })
    }

    // 删除文件或目录
    filerDelete(path: string) {
        return http.delete<void>('filer/file', { params: { path } })
    }

    // 重命名文件或目录
    filerRename(path: string, target: string) {
        return http.post<void>('filer/rename', { path, target })
    }

    // 创建目录
    filerMkdir(path: string) {
        return http.post<void>('filer/dir', { path })
    }

    // 创建文件
    filerCreate(path: string, content = '', createOnly?: boolean) {
        return http.post<void>('filer/file', { path, content }, { params: { createOnly } })
    }

    // 读取文件内容
    filerRead(path: string) {
        return http.get<FilerRead>('filer/file', { params: { path } })
    }

    // 保存文件内容
    filerUpdate(path: string, content: string) {
        return http.put<void>('filer/file', { path, content })
    }

    // 修改文件权限
    filerChmod(path: string, mode: string) {
        return http.put<void>('filer/chmod', { path, mode })
    }

    // 计算目录大小
    filerDirSize(path: string) {
        return http.get<{ path: string; size: number }>('filer/dir-size', { params: { path } })
    }

    // 压缩文件或目录
    filerZip(path: string) {
        return http.post<void>('filer/zip', { path })
    }

    // 解压文件
    filerUnzip(path: string, targetDir?: string) {
        return http.post<void>('filer/unzip', { path, targetDir: targetDir || undefined })
    }

    // 上传文件
    filerUpload(formData: FormData, onProgress?: (percent: number) => void, signal?: AbortSignal) {
        return http.post<void>('filer/upload', formData, {
            headers: { 'Content-Type': 'multipart/form-data' },
            onUploadProgress: onProgress && (e => onProgress(e.total ? Math.round((e.loaded / e.total) * 100) : 0)),
            signal,
        })
    }

    // 下载文件
    filerDownload(path: string) {
        return httpBlob.get('filer/download', { params: { path }, responseType: 'blob' })
    }

    // 文件下载或预览地址
    filerDownloadURL(path: string, token = '', inline = false) {
        const params = new URLSearchParams({ path })
        if (inline) {
            params.set('inline', '1')
        }
        if (token) {
            params.set('token', token)
        }
        return absUrl(`filer/download?${params.toString()}`)
    }

    // ==================== APISIX 管理相关 ====================

    // 路由管理

    // 查询 APISIX 路由列表
    apisixRouteList(signal?: AbortSignal) {
        return http.get<ApisixRoute[]>('apisix/routes', { signal })
    }

    // 获取 APISIX 路由详情
    apisixRouteInspect(id: string) {
        return http.get<ApisixRoute>(`apisix/route/${id}`)
    }

    // 创建 APISIX 路由
    apisixRouteCreate(data: ApisixRoute) {
        return http.post('apisix/route', data)
    }

    // 更新 APISIX 路由
    apisixRouteUpdate(id: string, data: ApisixRoute) {
        return http.put(`apisix/route/${id}`, data)
    }

    // 切换 APISIX 路由状态
    apisixRouteStatusPatch(id: string, status: number) {
        return http.patch<void>(`apisix/route/${id}/status`, { status })
    }

    // 删除 APISIX 路由
    apisixRouteDelete(id: string) {
        return http.delete<void>(`apisix/route/${id}`)
    }

    // Consumer 管理

    // 查询 APISIX 消费者列表
    apisixConsumerList(signal?: AbortSignal) {
        return http.get<ApisixConsumer[]>('apisix/consumers', { signal })
    }

    // 创建 APISIX 消费者
    apisixConsumerCreate(data: ApisixConsumerCreate) {
        return http.post<ApisixConsumer>('apisix/consumer', data)
    }

    // 更新 APISIX 消费者
    apisixConsumerUpdate(username: string, data: ApisixConsumerUpdate) {
        return http.put(`apisix/consumer/${username}`, data)
    }

    // 删除 APISIX 消费者
    apisixConsumerDelete(username: string) {
        return http.delete<void>(`apisix/consumer/${username}`)
    }

    // 访问授权管理

    // 查询 APISIX 路由访问授权
    apisixWhitelistInspect(signal?: AbortSignal) {
        return http.get<ApisixRoute[]>('apisix/whitelist', { signal })
    }

    // 配置 APISIX 路由访问授权
    apisixWhitelistCreate(payload: ApisixWhitelistCreate) {
        return http.post<ApisixRoute>('apisix/whitelist', payload)
    }

    // 新建用户并加入 APISIX 访问授权
    apisixWhitelistUserCreate(payload: ApisixWhitelistUserCreate) {
        return http.post<ApisixRoute>('apisix/whitelist/user', payload)
    }

    // PluginConfig 管理

    // 查询 APISIX 插件配置列表
    apisixPluginConfigList(signal?: AbortSignal) {
        return http.get<ApisixPluginConfig[]>('apisix/plugin-configs', { signal })
    }

    // 创建 APISIX 插件配置
    apisixPluginConfigCreate(data: ApisixPluginConfigUpsert) {
        return http.post('apisix/plugin-config', data)
    }

    // 更新 APISIX 插件配置
    apisixPluginConfigUpdate(id: string, data: ApisixPluginConfigUpsert) {
        return http.put(`apisix/plugin-config/${id}`, data)
    }

    // 删除 APISIX 插件配置
    apisixPluginConfigDelete(id: string) {
        return http.delete<void>(`apisix/plugin-config/${id}`)
    }

    // Upstream 管理

    // 查询 APISIX 上游列表
    apisixUpstreamList(signal?: AbortSignal) {
        return http.get<ApisixUpstream[]>('apisix/upstreams', { signal })
    }

    // 创建 APISIX 上游
    apisixUpstreamCreate(data: ApisixUpstreamCreate) {
        return http.post('apisix/upstream', data)
    }

    // 更新 APISIX 上游
    apisixUpstreamUpdate(id: string, data: ApisixUpstreamUpdate) {
        return http.put(`apisix/upstream/${id}`, data)
    }

    // 删除 APISIX 上游
    apisixUpstreamDelete(id: string) {
        return http.delete<void>(`apisix/upstream/${id}`)
    }

    // SSL 管理

    // 查询 APISIX 证书列表
    apisixSSLList(signal?: AbortSignal) {
        return http.get<ApisixSSL[]>('apisix/ssls', { signal })
    }

    // 创建 APISIX 证书
    apisixSSLCreate(data: ApisixSSLCreate) {
        return http.post('apisix/ssl', data)
    }

    // 更新 APISIX 证书
    apisixSSLUpdate(id: string, data: ApisixSSLUpdate) {
        return http.put(`apisix/ssl/${id}`, data)
    }

    // 删除 APISIX 证书
    apisixSSLDelete(id: string) {
        return http.delete<void>(`apisix/ssl/${id}`)
    }

    // 查询 APISIX 插件列表
    apisixPluginList() {
        return http.get<Record<string, { schema: Record<string, unknown> }>>('apisix/plugins')
    }

    // ==================== Caddy 网关相关 ====================

    // 查询 Caddy 概览
    caddyInfoInspect() {
        return http.get<CaddyInfo>('caddy/info', { timeout: 10_000 })
    }

    // 查询 Caddy 全局选项
    caddyGlobalInspect() {
        return http.get<CaddyGlobal>('caddy/global')
    }

    // 更新 Caddy 全局选项
    caddyGlobalUpdate(data: CaddyGlobal) {
        return http.put<void>('caddy/global', data)
    }

    // 查询 Caddy 完整配置
    caddyConfigInspect() {
        return http.get<unknown>('caddy/config')
    }

    // 整体替换 Caddy 配置
    caddyConfigLoad(config: unknown) {
        return http.post<void>('caddy/config', { config })
    }

    // 查询 Caddy 路由快照，附带用于并发校验的版本号
    caddyRouteSnapshot(server?: string) {
        return http.get<CaddyRouteSnapshot>('caddy/routes', {
            params: { server, snapshot: true }
        })
    }

    // 创建 Caddy 路由
    caddyRouteCreate(data: CaddyRouteUpsert, server?: string, placement?: CaddyRoutePlacement) {
        return http.post<{ index: number }>('caddy/route', data, {
            params: { server, index: placement?.index, revision: placement?.revision }
        })
    }

    // 更新 Caddy 路由
    caddyRouteUpdate(index: number, data: CaddyRouteUpsert, server?: string, revision?: string) {
        return http.put<void>(`caddy/route/${index}`, data, {
            params: { server, revision }
        })
    }

    // 删除 Caddy 路由
    caddyRouteDelete(index: number, server?: string, revision?: string) {
        return http.delete<void>(`caddy/route/${index}`, {
            params: { server, revision }
        })
    }

    // 调整 Caddy 路由顺序
    caddyRouteMove(index: number, placement: CaddyRoutePlacement, server?: string) {
        return http.put<void>(`caddy/route/${index}/position`, placement, {
            params: { server }
        })
    }

    // 查询 Caddy 服务列表
    caddyServerList() {
        return http.get<CaddyServerInfo[]>('caddy/servers')
    }

    // 获取 Caddy 服务详情
    caddyServerInspect(id: string) {
        return http.get<CaddyServerDetail>(`caddy/server/${encodeURIComponent(id)}`)
    }

    // 创建 Caddy 服务
    caddyServerCreate(data: CaddyServerCreate) {
        return http.post<void>('caddy/server', data)
    }

    // 更新 Caddy 服务
    caddyServerUpdate(id: string, data: CaddyServerUpdate) {
        return http.put<void>(`caddy/server/${encodeURIComponent(id)}`, data)
    }

    // 删除 Caddy 服务
    caddyServerDelete(id: string) {
        return http.delete<void>(`caddy/server/${encodeURIComponent(id)}`)
    }

    // 查询 Caddy SSL 证书列表
    caddyCertList() {
        return http.get<CaddyCert[]>('caddy/certs')
    }

    // 创建 Caddy SSL 证书
    caddyCertCreate(data: CaddyCert) {
        return http.post<void>('caddy/cert', data)
    }

    // 更新 Caddy SSL 证书
    caddyCertUpdate(key: string, data: CaddyCert) {
        return http.put<void>(`caddy/cert/${encodeURIComponent(key)}`, data)
    }

    // 删除 Caddy SSL 证书
    caddyCertDelete(key: string) {
        return http.delete<void>(`caddy/cert/${encodeURIComponent(key)}`)
    }

    // ─── Caddy Basic Auth ───

    // 查询 Caddy Basic Auth 路由列表
    caddyBasicAuthList(server?: string) {
        return http.get<CaddyBasicAuthRoute[]>('caddy/basic-auth', { params: server ? { server } : {} })
    }

    // 添加 Caddy Basic Auth 账号
    caddyBasicAuthUserCreate(routeIndex: number, data: CaddyBasicAuthUserCreate, server?: string) {
        return http.post<void>(`caddy/basic-auth/${routeIndex}/users`, data, { params: server ? { server } : {} })
    }

    // 查询 Caddy Basic Auth 路由快照，附带用于并发校验的版本号
    caddyBasicAuthSnapshot(server?: string) {
        return http.get<CaddyBasicAuthSnapshot>('caddy/basic-auth', {
            params: { server, snapshot: true }
        })
    }

    // 删除 Caddy Basic Auth 账号
    caddyBasicAuthUserDelete(routeIndex: number, username: string, server: string, revision: string) {
        return http.delete<void>(`caddy/basic-auth/${routeIndex}/users/${encodeURIComponent(username)}`, {
            params: { server, revision }
        })
    }

    // 更新 Caddy Basic Auth 配置
    caddyBasicAuthUpdate(routeIndex: number, data: CaddyBasicAuthConfigUpdate, server?: string) {
        return http.put<void>(`caddy/basic-auth/${routeIndex}/config`, data, { params: server ? { server } : {} })
    }

    // ==================== Docker 服务相关 ====================

    // 查询 Docker 概览信息
    dockerInfo() {
        return http.get<DockerInfo>('docker/info', { timeout: 10_000 })
    }

    // 容器管理

    // 查询容器列表
    dockerContainerList(all = false, filters?: { id?: string[]; name?: string[] }, signal?: AbortSignal) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            params: { all, filters: filters && JSON.stringify(filters) }, signal, timeout: 10_000,
        })
    }

    // 查询健康检查失败的容器
    dockerUnhealthyList(signal: AbortSignal) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            params: { all: true, filters: JSON.stringify({ health: ['unhealthy'] }) },
            signal, timeout: MONITOR_TIMEOUT, inlineErrors: true,
        })
    }

    // 查询终端对应的容器
    dockerTerminalContainer(id: string) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            params: { all: true, filters: JSON.stringify({ id: [id] }) }, timeout: 10_000, inlineErrors: true,
        })
    }

    // 获取容器详情
    dockerContainerInspect(id: string) {
        return http.get<DockerContainerDetail>(`docker/container/${id}`)
    }

    // 执行容器操作
    dockerContainerAction(id: string, action: string) {
        return http.post<void>(`docker/container/${id}/action`, { action })
    }

    // 创建容器
    dockerContainerCreate(data: DockerContainerCreate, signal: AbortSignal, duringUpgrade = false, nodeId?: string) {
        return http.post<DockerContainerCreateResult>('docker/container', data, {
            timeout: 120_000,
            signal,
            ...upgradeTarget(nodeId),
            silentError: duringUpgrade ? isSubmitDisconnect : undefined,
        })
    }

    // 获取容器资源统计
    dockerContainerStats(id: string, signal?: AbortSignal) {
        return http.get<DockerContainerStats>(`docker/container/${id}/stats`, { signal, timeout: 10_000 })
    }

    // ==================== 容器文件管理 ====================

    // 查询容器目录文件列表
    dockerContainerFileList(id: string, path: string) {
        return http.get<{ path: string; files: ContainerFileInfo[] }>(`docker/container/${id}/file/ls`, { params: { path } })
    }

    // 下载容器文件
    dockerContainerFileDownload(id: string, path: string, onProgress?: (percent: number) => void) {
        return httpBlob.get(`docker/container/${id}/file/download`, {
            params: { path },
            responseType: 'blob',
            ...remoteDownloadOptions(onProgress),
        })
    }

    // 容器文件的下载地址
    dockerContainerFileURL(id: string, path: string, token = '') {
        const params = new URLSearchParams({ path })
        if (token) {
            params.set('token', token)
        }
        return absUrl(`docker/container/${id}/file/download?${params.toString()}`)
    }

    // 上传文件到容器
    dockerContainerFileUpload(id: string, path: string, formData: FormData, onProgress?: (percent: number) => void, signal?: AbortSignal) {
        return http.post<void>(`docker/container/${id}/file/upload`, formData, {
            ...remoteUploadOptions(onProgress), params: { path }, signal,
        })
    }

    // 删除容器文件
    dockerContainerFileDelete(id: string, path: string, recursive = false) {
        return http.delete<void>(`docker/container/${id}/file/rm`, { params: { path, recursive: recursive || undefined } })
    }

    // 在容器中创建目录
    dockerContainerFileMkdir(id: string, path: string) {
        return http.post<void>(`docker/container/${id}/file/mkdir`, { path })
    }

    // 重命名容器文件
    dockerContainerFileRename(id: string, oldPath: string, newPath: string) {
        return http.post<void>(`docker/container/${id}/file/rename`, { oldPath, newPath })
    }

    // 读取容器文件
    dockerContainerFileRead(id: string, path: string) {
        return http.get<{ content: string }>(`docker/container/${id}/file/read`, { params: { path } })
    }

    // 写入容器文件
    dockerContainerFileWrite(id: string, path: string, content: string, createOnly?: boolean) {
        return http.post<void>(`docker/container/${id}/file/write`, { path, content }, { params: { createOnly } })
    }

    // 修改容器文件权限
    dockerContainerFileChmod(id: string, path: string, mode: string) {
        return http.post<void>(`docker/container/${id}/file/chmod`, { path, mode })
    }

    // 读取 Docker Compose 配置
    composeDockerInspect(name: string, force = false) {
        return http.get<DockerContainerCompose>(`compose/docker/${name}`, { ...composeReadErrors, params: force ? { force: 'true' } : undefined })
    }

    // 查询部署历史
    composeHistoryList(target: ComposeDeployTarget, name: string) {
        return http.get<ComposeHistoryInfo[]>(`compose/${target}/${encodeURIComponent(name)}/history`, composeReadErrors)
    }

    // 读取历史版本的配置
    composeHistoryInspect(target: ComposeDeployTarget, name: string, revision: string) {
        return http.get<ComposeConfigDetail>(`compose/${target}/${encodeURIComponent(name)}`, { ...composeReadErrors, params: { revision } })
    }

    // 镜像管理

    // 查询镜像列表
    dockerImageList(all = false) {
        return http.get<DockerImageInfo[]>('docker/images', { params: { all } })
    }

    // 获取镜像详情
    dockerImageInspect(id: string) {
        return http.get<DockerImageDetail>(`docker/image/${id}`)
    }

    // 执行镜像操作
    dockerImageAction(id: string, action: string) {
        return http.post<void>(`docker/image/${id}/action`, { action })
    }

    // 添加镜像标签
    dockerImageTag(id: string, repoTag: string) {
        return http.post<void>(`docker/image/${id}/tag`, { repoTag })
    }

    // 搜索镜像
    dockerImageSearch(name: string) {
        return http.get<DockerImageSearchResult[]>('docker/images/search', { params: { name } })
    }

    // 构建镜像
    dockerImageBuild(dockerfile: string, tag = '') {
        return http.post<void>('docker/image/build', { dockerfile, tag })
    }

    // 清理镜像
    dockerImagePrune(data: DockerImagePrune = {}) {
        return http.post<DockerImagePruneResult>('docker/image/prune', data)
    }

    // 推送镜像
    dockerImagePush(image: string, registryUrl: string, namespace: string) {
        return http.post<void>('docker/image/push', { image, registryUrl, namespace })
    }

    // 拉取镜像
    dockerImagePull(image: string, registryUrl: string, namespace: string) {
        return http.post<void>('docker/image/pull', { image, registryUrl, namespace })
    }

    // 网络管理

    // 查询网络列表
    dockerNetworkList(signal?: AbortSignal) {
        return http.get<DockerNetworkInfo[]>('docker/networks', { signal, timeout: 10_000 })
    }

    // 获取网络详情
    dockerNetworkInspect(id: string) {
        return http.get<DockerNetworkDetail>(`docker/network/${id}`)
    }

    // 执行网络操作
    dockerNetworkAction(id: string, action: string) {
        return http.post<void>(`docker/network/${id}/action`, { action })
    }

    // 创建网络
    dockerNetworkCreate(data: DockerNetworkCreate) {
        return http.post('docker/network', data)
    }

    // 卷管理

    // 查询数据卷列表
    dockerVolumeList() {
        return http.get<DockerVolumeInfo[]>('docker/volumes')
    }

    // 获取数据卷详情
    dockerVolumeInspect(name: string) {
        return http.get<DockerVolumeDetail>(`docker/volume/${encodeURIComponent(name)}`)
    }

    // 执行数据卷操作
    dockerVolumeAction(name: string, action: string) {
        return http.post<void>(`docker/volume/${encodeURIComponent(name)}/action`, { action })
    }

    // 创建数据卷
    dockerVolumeCreate(data: DockerVolumeCreate) {
        return http.post('docker/volume', data)
    }

    // 镜像仓库管理

    // 查询镜像仓库列表
    dockerRegistryList() {
        return http.get<DockerRegistryInfo[]>('docker/registries')
    }

    // 添加镜像仓库
    dockerRegistryCreate(data: DockerRegistryUpsert) {
        return http.post<void>('docker/registry', data)
    }

    // 更新镜像仓库
    dockerRegistryUpdate(url: string, data: DockerRegistryUpsert) {
        return http.put<void>(`docker/registry?url=${encodeURIComponent(url)}`, data)
    }

    // 删除镜像仓库
    dockerRegistryDelete(url: string) {
        return http.delete<void>(`docker/registry?url=${encodeURIComponent(url)}`)
    }

    // ==================== Docker Swarm ====================

    // 获取 Swarm 集群信息
    swarmInfo() {
        return http.get<SwarmInfo>('swarm/info', { timeout: 10_000 })
    }

    // 查询 Swarm 节点列表
    swarmNodeList() {
        return http.get<SwarmNodeInfo[]>('swarm/nodes')
    }

    // 查询集群节点，供监控页使用
    swarmMonitorNodes(signal: AbortSignal) {
        return http.get<SwarmNodeInfo[]>('swarm/nodes', { signal, timeout: 10_000, inlineErrors: true })
    }

    // 获取 Swarm 加入令牌
    swarmJoinToken() {
        return http.get<{ worker: string; manager: string }>('swarm/token')
    }

    // 获取 Swarm 节点详情
    swarmNodeInspect(id: string) {
        return http.get<SwarmNodeDetail>(`swarm/node/${id}`)
    }

    // 更新 Swarm 节点标签
    swarmNodeLabelUpdate(id: string, data: SwarmNodeLabelUpdate) {
        return http.put<void>(`swarm/node/${id}/labels`, data)
    }

    // 执行 Swarm 节点操作
    swarmNodeAction(id: string, action: string) {
        return http.post<void>(`swarm/node/${id}/action`, { action })
    }

    // 查询 Swarm 节点运行服务
    swarmNodeServiceList(id: string) {
        return http.get<SwarmServiceInfo[]>(`swarm/node/${id}/services`)
    }

    // 服务管理

    // 查询 Swarm 服务列表
    swarmServiceList(signal?: AbortSignal) {
        return http.get<SwarmServiceInfo[]>('swarm/services', { signal, timeout: 10_000 })
    }

    // 获取 Swarm 服务详情
    swarmServiceInspect(id: string) {
        return http.get<SwarmServiceDetail>(`swarm/service/${id}`, { timeout: 10_000 })
    }

    // 执行 Swarm 服务操作
    swarmServiceAction(id: string, action: string, replicas?: number) {
        return http.post<void>(`swarm/service/${id}/action`, { action, replicas })
    }

    // 创建 Swarm 服务
    swarmServiceCreate(data: SwarmServiceCreate) {
        return http.post('swarm/service', data)
    }

    // 读取 Swarm Stack 配置
    composeSwarmInspect(name: string, force = false) {
        return http.get<SwarmServiceCompose>(`compose/swarm/${name}`, { ...composeReadErrors, params: force ? { force: 'true' } : undefined })
    }

    // 查询 Swarm 任务列表
    swarmTaskList(serviceID?: string, options?: { signal?: AbortSignal; inlineErrors?: boolean }) {
        return http.get<SwarmTask[]>('swarm/tasks', {
            ...options, params: serviceID ? { serviceID } : undefined, timeout: 10_000,
        })
    }

    // ==================== Compose 部署 ====================

    // 部署 Docker Compose 应用
    composeDockerDeploy(data: ComposeDeploy) {
        return http.post<ComposeDeployResult>('compose/docker', this.composeDeployForm(data))
    }

    // 部署 Swarm Stack 应用
    composeSwarmDeploy(data: ComposeDeploy) {
        return http.post<ComposeDeployResult>('compose/swarm', this.composeDeployForm(data))
    }

    // 将部署参数转换为表单
    private composeDeployForm(data: ComposeDeploy) {
        const form = new FormData()
        form.append('content', data.content)
        if (data.envContent !== undefined) {
            form.append('envContent', data.envContent)
        }
        // 文件优先，二者互斥
        if (data.initFile) {
            form.append('initFile', data.initFile)
        } else if (data.initURL) {
            form.append('initURL', data.initURL)
        }
        return form
    }

    // 重新部署 Docker Compose 应用
    composeDockerRedeploy(name: string, data: ComposeRedeploy) {
        return http.put<ComposeDeployResult>(`compose/docker/${name}`, data)
    }

    // 重新部署 Swarm Stack 应用
    composeSwarmRedeploy(name: string, data: ComposeRedeploy) {
        return http.put<ComposeDeployResult>(`compose/swarm/${name}`, data)
    }

    // ==================== Local 本机管理 ====================

    // 查询进程列表
    localProcessList() {
        return http.get<SystemProcessList>('local/processes')
    }

    // 终止进程
    localProcessKill(pid: number, force = false) {
        return http.post<{ pid: number }>(`local/process/${pid}/kill`, { force })
    }

    // ==================== 监控指标 ====================

    // 查询指标状态
    metricsStatus(signal?: AbortSignal) {
        return http.get<MetricsSourceStatus[]>('metrics/status', { signal })
    }

    // 开关网关指标
    metricsGatewayUpdate(name: MetricsGatewayName, enabled: boolean) {
        return http.put<void>(`${name}/metrics`, { enabled })
    }

    // ==================== 监控查询 ====================

    // 查询主机监控，since 为 0 时只返回最新一条
    monitorHostInspect(params: { since: 0 }, signal?: AbortSignal): Promise<{ payload?: MonitorHostRecord | null }>
    monitorHostInspect(params: { since: number }, signal?: AbortSignal): Promise<{ payload?: MonitorHostRecord[] }>
    monitorHostInspect(params: { since: number }, signal?: AbortSignal): Promise<{ payload?: MonitorHostRecord | MonitorHostRecord[] | null }> {
        return http.get<MonitorHostRecord | MonitorHostRecord[] | null>('monitor/host', { params, signal, timeout: 10_000 })
    }

    // 查询容器监控历史
    monitorContainerHistory(params: { id: string; name?: string; since: number }, options?: { signal?: AbortSignal; timeout?: number; inlineErrors?: boolean }) {
        return http.get<MonitorContainerRecord[]>('monitor/container', { ...options, params })
    }

    // 查询容器最新用量
    monitorContainerSample(id: string, signal: AbortSignal) {
        return http.get<MonitorContainerRecord | null>('monitor/container', {
            params: { id, since: 0 }, signal, timeout: MONITOR_TIMEOUT, inlineErrors: true,
        })
    }

    // 批量查询容器监控
    monitorContainerList(signal: AbortSignal) {
        return http.get<ContainerSnapshotResult>('monitor/containers', { signal, timeout: 10_000, inlineErrors: true })
    }

    // 查询 APISIX 监控
    monitorApisixInspect(since: number, signal: AbortSignal) {
        return http.get<ApisixMonitorResult>('monitor/apisix', { params: { since }, signal, timeout: 10_000, inlineErrors: true })
    }

    // 查询 Caddy 监控
    monitorCaddyInspect(since: number, signal: AbortSignal) {
        return http.get<CaddyMonitorResult>('monitor/caddy', { params: { since }, signal, timeout: 10_000, inlineErrors: true })
    }

    // 查询 Swarm 监控
    monitorSwarmInspect(since: number, nodeId: string, signal: AbortSignal) {
        return http.get<SwarmResourcesResult>('monitor/swarm', {
            baseURL: nodePath(nodeId) + 'api/', params: { since }, signal, timeout: 10_000, inlineErrors: true,
        })
    }

    // ==================== Cron 计划任务 ====================

    // 获取可用脚本类型
    cronTypeList() {
        return http.get<{ types: CronTypeInfo[] }>('cron/types')
    }

    // 查询计划任务列表
    cronJobList() {
        return http.get<CronJobList>('cron/jobs')
    }

    // 创建计划任务
    cronJobCreate(data: CronJobCreate) {
        return http.post<{ job: CronJob }>('cron/jobs', data)
    }

    // 更新计划任务
    cronJobUpdate(id: string, data: CronJobUpdate) {
        return http.put<{ job: CronJob }>(`cron/jobs/${id}`, data)
    }

    // 删除计划任务
    cronJobDelete(id: string) {
        return http.delete<void>(`cron/jobs/${id}`)
    }

    // 立即执行任务
    cronJobRun(id: string) {
        return http.post<void>(`cron/jobs/${id}/run`, {})
    }

    // 启用或禁用任务
    cronJobStatusPatch(id: string, enabled: boolean) {
        return http.patch<void>(`cron/jobs/${id}`, { enabled })
    }

    // 查询任务执行历史
    cronJobLogs(id: string, limit = 50, signal?: AbortSignal) {
        return http.get<CronJobLogList>(`cron/jobs/${id}/logs`, { params: { limit }, signal })
    }

    // ==================== 远程凭据管理 ====================

    // 查询远程凭据列表
    remoteCredentialList() {
        return http.get<RemoteCredentialInfo[]>('remote/credentials')
    }

    // 添加远程凭据
    remoteCredentialCreate(data: RemoteCredentialUpsert) {
        return http.post<RemoteCredentialInfo>('remote/credential', data)
    }

    // 更新远程凭据
    remoteCredentialUpdate(id: string, data: RemoteCredentialUpsert) {
        return http.put<RemoteCredentialInfo>(`remote/credential/${id}`, data)
    }

    // 删除远程凭据
    remoteCredentialDelete(id: string) {
        return http.delete<void>(`remote/credential/${id}`)
    }

    // ==================== 远程主机管理 ====================

    // 查询远程主机列表
    remoteHostList() {
        return http.get<RemoteHostInfo[]>('remote/hosts')
    }

    // 获取 远程主机详情
    remoteHostInspect(id: string) {
        return http.get<RemoteHostInfo>(`remote/host/${id}`)
    }

    // 添加远程主机
    remoteHostCreate(data: RemoteHostUpsert) {
        return http.post<RemoteHostInfo>('remote/host', data)
    }

    // 更新远程主机
    remoteHostUpdate(id: string, data: RemoteHostUpsert) {
        return http.put<RemoteHostInfo>(`remote/host/${id}`, data)
    }

    // 删除远程主机
    remoteHostDelete(id: string) {
        return http.delete<void>(`remote/host/${id}`)
    }

    // ==================== Node 节点管理 ====================

    // 探测升级后的节点是否恢复
    nodeUpgradeProbe(id: string, signal: AbortSignal) {
        return http.get<BootstrapData>('overview/bootstrap', { ...upgradeTarget(id), signal, timeout: 10_000 })
    }

    // 查询指定节点的主机用量
    nodeHostInspect(id: string, signal: AbortSignal) {
        return http.get<MonitorHostRecord | null>('monitor/host', {
            baseURL: nodePath(id) + 'api/', params: { since: 0 }, signal, timeout: MONITOR_TIMEOUT, inlineErrors: !!id,
        })
    }

    // 查询指定节点的容器
    nodeContainerList(id: string, signal?: AbortSignal) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            baseURL: nodePath(id) + 'api/', params: { all: false }, signal, timeout: 5_000, inlineErrors: true,
        })
    }

    // 查询指定节点的网络
    nodeNetworkList(id: string, signal?: AbortSignal) {
        return http.get<DockerNetworkInfo[]>('docker/networks', {
            baseURL: nodePath(id) + 'api/', signal, timeout: 5_000, inlineErrors: true,
        })
    }

    // 查询节点列表
    nodeList() {
        return http.get<NodeInfo[]>('node/nodes', { timeout: 10_000 })
    }

    // 创建节点并返回接入令牌
    nodeCreate(data: NodeCreate) {
        return http.post<NodeCreateResult>('node', data)
    }

    // 更新节点信息
    nodeUpdate(id: string, data: NodeUpdate) {
        return http.put<NodeInfo>(`node/${id}`, data)
    }

    // 吊销节点，使其令牌失效
    nodeRevoke(id: string) {
        return http.post<void>(`node/${id}/revoke`)
    }

    // 删除节点
    nodeDelete(id: string) {
        return http.delete<void>(`node/${id}`)
    }

    // 更新节点的端口转发规则
    nodePortMapUpdate(id: string, data: NodePortMapUpdate) {
        return http.put<NodeInfo>(`node/${id}/portmap`, data)
    }

    // ==================== SFTP 文件管理 ====================

    // 查询远程目录文件列表
    remoteSftpList(hostId: string, path: string) {
        return http.get<SFTPListResult>(`remote/sftp/${hostId}/ls`, { params: { path } })
    }

    // 上传文件到远程主机
    remoteSftpUpload(hostId: string, path: string, formData: FormData, onProgress?: (percent: number) => void, signal?: AbortSignal) {
        return http.post<void>(`remote/sftp/${hostId}/upload`, formData, {
            ...remoteUploadOptions(onProgress), params: { path }, signal,
        })
    }

    // 下载远程文件
    remoteSftpDownload(hostId: string, path: string, onProgress?: (percent: number) => void) {
        return httpBlob.get(`remote/sftp/${hostId}/download`, {
            params: { path },
            responseType: 'blob',
            ...remoteDownloadOptions(onProgress),
        })
    }

    // 远程文件的下载地址
    remoteSftpDownloadURL(hostId: string, path: string, token = '') {
        const params = new URLSearchParams({ path })
        if (token) {
            params.set('token', token)
        }
        return absUrl(`remote/sftp/${hostId}/download?${params.toString()}`)
    }

    // 删除远程文件或目录
    remoteSftpDelete(hostId: string, path: string, recursive = false) {
        return http.delete<void>(`remote/sftp/${hostId}/rm`, { params: { path, recursive: recursive || undefined } })
    }

    // 创建远程目录
    remoteSftpMkdir(hostId: string, data: SFTPMkdir) {
        return http.post<void>(`remote/sftp/${hostId}/mkdir`, data)
    }

    // 重命名远程文件
    remoteSftpRename(hostId: string, data: SFTPRename) {
        return http.post<void>(`remote/sftp/${hostId}/rename`, data)
    }

    // ─── SFTP 文件操作 ───

    // 修改远程文件权限
    remoteSftpFileChmod(hostId: string, data: SFTPChmod) {
        return http.post<void>(`remote/sftp/${hostId}/chmod`, data)
    }

    // 读取远程文件
    remoteSftpRead(hostId: string, path: string) {
        return http.get<{ content: string }>(`remote/sftp/${hostId}/read`, { params: { path } })
    }

    // 写入远程文件
    remoteSftpWrite(hostId: string, data: SFTPWrite, createOnly?: boolean) {
        return http.post<void>(`remote/sftp/${hostId}/write`, data, { params: { createOnly } })
    }

    // 计算远程目录大小
    remoteSftpDirSize(hostId: string, path: string) {
        return http.get<{ path: string; size: number }>(`remote/sftp/${hostId}/dir-size`, { params: { path } })
    }
}

// 导出单例实例
export default new ApiService()
