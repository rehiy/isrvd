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
    CaddyRoute,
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
    // SSH
    SSHCredentialInfo,
    SSHCredentialUpsert,
    SSHHostInfo,
    SSHHostUpsert,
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

const MONITOR_TIMEOUT = 5_000
const CONFIG_RELOAD_STATUSES = [502, 503]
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

const remoteUploadOptions = (onProgress?: (percent: number) => void) => ({
    headers: { 'Content-Type': 'multipart/form-data' },
    onUploadProgress: onProgress && (({ loaded, total }: { loaded: number; total?: number }) => {
        if (total) {
            onProgress(Math.floor((loaded / total) * 100))
        }
    }),
})

const remoteDownloadOptions = (onProgress?: (percent: number) => void) => ({
    onDownloadProgress: onProgress && (({ loaded, total }: { loaded: number; total?: number }) => {
        if (total) {
            onProgress(Math.round((loaded / total) * 100))
        }
    }),
})

export const isConfigReloadError = (error: unknown) => {
    const status = isAxiosError(error) ? error.response?.status : undefined
    return status !== undefined && CONFIG_RELOAD_STATUSES.includes(status)
}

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

export const isUpgradeSubmitDisconnect = (error: unknown): boolean => {
    const response = isAxiosError<{ success?: boolean }>(error) ? error.response : undefined
    const rejected = response && [502, 503].includes(response.status) && response.data?.success === false
    return !rejected && isUpgradeDisconnect(error)
}

// API 服务类，统一管理所有 API 请求
class ApiService {
    // ==================== Overview 系统概览 ====================

    overviewBootstrap(afterConfigSave = false) {
        return http.get<BootstrapData>('overview/bootstrap', afterConfigSave
            ? { headers: { 'Cache-Control': 'no-cache' }, signal: AbortSignal.timeout(15_000) }
            : { timeout: 10_000 })
    }

    overviewVersion(signal?: AbortSignal, nodeId?: string) {
        return http.get<SystemVersionInfo>('overview/version', { timeout: 35_000, signal, ...upgradeTarget(nodeId) })
    }

    overviewCurrentVersion(signal: AbortSignal, deadline?: number, nodeId?: string) {
        const timeout = deadline === undefined ? 10_000 : Math.min(10_000, Math.max(1, deadline - Date.now()))
        return http.get<SystemVersionInfo>('overview/version', {
            params: { current: 1 }, timeout, signal, ...upgradeTarget(nodeId),
            silentError: deadline === undefined ? undefined : isUpgradeDisconnect,
        })
    }

    overviewUpgrade(signal: AbortSignal, nodeId?: string) {
        return http.post('overview/upgrade', {}, {
            timeout: 10_000,
            signal,
            ...upgradeTarget(nodeId),
            silentError: isUpgradeSubmitDisconnect,
        })
    }

    // ==================== System 系统相关 ====================

    systemConfig(signal?: AbortSignal, duringReload = false) {
        return http.get<AllConfig | SystemConfigResult>('system/config', {
            params: { stored: true }, signal, silentError: duringReload ? isConfigReloadError : undefined,
        })
    }

    systemConfigUpdate(data: Partial<AllConfig> & { baseRevision?: string }) {
        return http.put<SystemConfigUpdateResult>('system/config', data)
    }

    systemAuditLogList(params?: { username?: string; limit?: number }) {
        return http.get<AuditLog[]>('system/audit/logs', { params })
    }

    // ==================== Copilot 接口目录 ====================

    copilotCatalog(params?: { tag?: string; q?: string; path?: string; method?: string }, signal?: AbortSignal) {
        return http.get('copilot/catalog', { params, signal, inlineErrors: true })
    }

    copilotOperationRun(method: 'get' | 'delete' | 'put' | 'patch' | 'post', path: string, query: Record<string, unknown>, body: unknown, signal: AbortSignal) {
        const config = { params: query, signal, inlineErrors: true }
        if (method === 'get' || method === 'delete') {
            return http[method](path, config)
        }
        return http[method](path, body ?? {}, config)
    }

    // ==================== Account 账户相关 ====================

    accountLogin(data: AuthLogin) {
        return http.post<AuthLoginResult>('account/login', data)
    }

    accountOIDCExchange(data: OIDCExchange) {
        return http.post<AuthLoginResult>('account/oidc/exchange', data)
    }

    accountRouteList(inlineErrors = false) {
        return http.get<Route[]>('account/routes', inlineErrors ? { inlineErrors, timeout: 5_000 } : undefined)
    }

    accountMemberList() {
        return http.get<MemberInfo[]>('account/members')
    }

    accountMemberCreate(data: MemberUpsert) {
        return http.post<void>('account/member', data)
    }

    accountMemberUpdate(username: string, data: MemberUpsert) {
        return http.put<void>(`account/member/${encodeURIComponent(username)}`, data)
    }

    accountMemberDelete(username: string) {
        return http.delete<void>(`account/member/${encodeURIComponent(username)}`)
    }

    accountTokenCreate(data: ApiTokenCreate) {
        return http.post<ApiTokenResult>('account/token', data)
    }

    accountPasswordChange(data: ChangePassword) {
        return http.put<void>('account/password', data)
    }

    accountTwoFactorStatus() {
        return http.get<TwoFactorStatus>('account/2fa/status')
    }

    accountTOTPBegin() {
        return http.post<TOTPBeginResult>('account/2fa/totp/begin', {})
    }

    accountTOTPEnable(data: TOTPVerify) {
        return http.post<void>('account/2fa/totp/enable', data)
    }

    accountTOTPDisable(data: TOTPVerify) {
        return http.post<void>('account/2fa/totp/disable', data)
    }

    // ==================== Passkey 认证相关 ====================

    accountPasskeyRegisterBegin(data: { displayName?: string } = {}) {
        return http.post<PasskeyBeginData<PasskeyCredentialCreationOptionsJSON>>(
            'account/passkey/register/begin',
            data,
        )
    }

    accountPasskeyRegisterFinish(sessionId: string, credential: PasskeyRegisterCredential) {
        return http.post<void>(`account/passkey/register/finish?sessionId=${encodeURIComponent(sessionId)}`, credential)
    }

    accountPasskeyLoginBegin(data: PasskeyBeginLoginData) {
        return http.post<PasskeyBeginData<PasskeyCredentialRequestOptionsJSON>>(
            'account/passkey/login/begin',
            data,
        )
    }

    accountPasskeyLoginFinish(sessionId: string, credential: PasskeyLoginCredential) {
        return http.post<PasskeyLoginResult>(`account/passkey/login/finish?sessionId=${encodeURIComponent(sessionId)}`, credential)
    }

    accountPasskeyCredentialList() {
        return http.get<PasskeyCredential[]>('account/passkey/credentials')
    }

    accountPasskeyCredentialNameUpdate(credentialId: string, displayName: string) {
        return http.put<void>(`account/passkey/credential/${credentialId}`, { displayName })
    }

    accountPasskeyCredentialDelete(credentialId: string) {
        return http.delete<void>(`account/passkey/credential/${credentialId}`)
    }

    // ==================== Filer 文件管理相关 ====================

    filerList(path: string) {
        return http.get<FilerList>('filer/files', { params: { path } })
    }

    filerDelete(path: string) {
        return http.delete<void>('filer/file', { params: { path } })
    }

    filerRename(path: string, target: string) {
        return http.post<void>('filer/rename', { path, target })
    }

    filerMkdir(path: string) {
        return http.post<void>('filer/dir', { path })
    }

    filerCreate(path: string, content = '', createOnly?: boolean) {
        return http.post<void>('filer/file', { path, content }, { params: { createOnly } })
    }

    filerRead(path: string) {
        return http.get<FilerRead>('filer/file', { params: { path } })
    }

    filerUpdate(path: string, content: string) {
        return http.put<void>('filer/file', { path, content })
    }

    filerChmod(path: string, mode: string) {
        return http.put<void>('filer/chmod', { path, mode })
    }

    filerDirSize(path: string) {
        return http.get<{ path: string; size: number }>('filer/dir-size', { params: { path } })
    }

    filerZip(path: string) {
        return http.post<void>('filer/zip', { path })
    }

    filerUnzip(path: string, targetDir?: string) {
        return http.post<void>('filer/unzip', { path, targetDir: targetDir || undefined })
    }

    filerUpload(formData: FormData, onProgress?: (percent: number) => void, signal?: AbortSignal) {
        return http.post<void>('filer/upload', formData, {
            headers: { 'Content-Type': 'multipart/form-data' },
            onUploadProgress: onProgress && (e => onProgress(e.total ? Math.round((e.loaded / e.total) * 100) : 0)),
            signal,
        })
    }

    filerDownload(path: string) {
        return httpBlob.get('filer/download', { params: { path }, responseType: 'blob' })
    }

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
    apisixRouteList(signal?: AbortSignal) {
        return http.get<ApisixRoute[]>('apisix/routes', { signal })
    }

    apisixRouteInspect(id: string) {
        return http.get<ApisixRoute>(`apisix/route/${id}`)
    }

    apisixRouteCreate(data: ApisixRoute) {
        return http.post('apisix/route', data)
    }

    apisixRouteUpdate(id: string, data: ApisixRoute) {
        return http.put(`apisix/route/${id}`, data)
    }

    apisixRouteStatusPatch(id: string, status: number) {
        return http.patch<void>(`apisix/route/${id}/status`, { status })
    }

    apisixRouteDelete(id: string) {
        return http.delete<void>(`apisix/route/${id}`)
    }

    // Consumer 管理
    apisixConsumerList(signal?: AbortSignal) {
        return http.get<ApisixConsumer[]>('apisix/consumers', { signal })
    }

    apisixConsumerCreate(data: ApisixConsumerCreate) {
        return http.post<ApisixConsumer>('apisix/consumer', data)
    }

    apisixConsumerUpdate(username: string, data: ApisixConsumerUpdate) {
        return http.put(`apisix/consumer/${username}`, data)
    }

    apisixConsumerDelete(username: string) {
        return http.delete<void>(`apisix/consumer/${username}`)
    }

    // 访问授权管理
    apisixWhitelistInspect(signal?: AbortSignal) {
        return http.get<ApisixRoute[]>('apisix/whitelist', { signal })
    }

    apisixWhitelistCreate(payload: ApisixWhitelistCreate) {
        return http.post<ApisixRoute>('apisix/whitelist', payload)
    }

    apisixWhitelistUserCreate(payload: ApisixWhitelistUserCreate) {
        return http.post<ApisixRoute>('apisix/whitelist/user', payload)
    }

    // PluginConfig 管理
    apisixPluginConfigList(signal?: AbortSignal) {
        return http.get<ApisixPluginConfig[]>('apisix/plugin-configs', { signal })
    }

    apisixPluginConfigCreate(data: ApisixPluginConfigUpsert) {
        return http.post('apisix/plugin-config', data)
    }

    apisixPluginConfigUpdate(id: string, data: ApisixPluginConfigUpsert) {
        return http.put(`apisix/plugin-config/${id}`, data)
    }

    apisixPluginConfigDelete(id: string) {
        return http.delete<void>(`apisix/plugin-config/${id}`)
    }

    // Upstream 管理
    apisixUpstreamList(signal?: AbortSignal) {
        return http.get<ApisixUpstream[]>('apisix/upstreams', { signal })
    }

    apisixUpstreamCreate(data: ApisixUpstreamCreate) {
        return http.post('apisix/upstream', data)
    }

    apisixUpstreamUpdate(id: string, data: ApisixUpstreamUpdate) {
        return http.put(`apisix/upstream/${id}`, data)
    }

    apisixUpstreamDelete(id: string) {
        return http.delete<void>(`apisix/upstream/${id}`)
    }

    // SSL 管理
    apisixSSLList(signal?: AbortSignal) {
        return http.get<ApisixSSL[]>('apisix/ssls', { signal })
    }

    apisixSSLCreate(data: ApisixSSLCreate) {
        return http.post('apisix/ssl', data)
    }

    apisixSSLUpdate(id: string, data: ApisixSSLUpdate) {
        return http.put(`apisix/ssl/${id}`, data)
    }

    apisixSSLDelete(id: string) {
        return http.delete<void>(`apisix/ssl/${id}`)
    }

    apisixPluginList() {
        return http.get<Record<string, { schema: Record<string, unknown> }>>('apisix/plugins')
    }

    // ==================== Caddy 网关相关 ====================

    caddyInfoInspect() {
        return http.get<CaddyInfo>('caddy/info', { timeout: 10_000 })
    }

    caddyGlobalInspect() {
        return http.get<CaddyGlobal>('caddy/global')
    }

    caddyGlobalUpdate(data: CaddyGlobal) {
        return http.put<void>('caddy/global', data)
    }

    caddyConfigInspect() {
        return http.get<unknown>('caddy/config')
    }

    caddyConfigLoad(config: unknown) {
        return http.post<void>('caddy/config', { config })
    }

    caddyRouteList(server?: string) {
        return http.get<CaddyRoute[]>('caddy/routes', { params: server ? { server } : {} })
    }

    caddyRouteSnapshot(server?: string) {
        return http.get<CaddyRouteSnapshot>('caddy/routes', {
            params: { server, snapshot: true }
        })
    }

    caddyRouteCreate(data: CaddyRouteUpsert, server?: string, placement?: CaddyRoutePlacement) {
        return http.post<{ index: number }>('caddy/route', data, {
            params: { server, index: placement?.index, revision: placement?.revision }
        })
    }

    caddyRouteUpdate(index: number, data: CaddyRouteUpsert, server?: string, revision?: string) {
        return http.put<void>(`caddy/route/${index}`, data, {
            params: { server, revision }
        })
    }

    caddyRouteDelete(index: number, server?: string, revision?: string) {
        return http.delete<void>(`caddy/route/${index}`, {
            params: { server, revision }
        })
    }

    caddyRouteMove(index: number, placement: CaddyRoutePlacement, server?: string) {
        return http.put<void>(`caddy/route/${index}/position`, placement, {
            params: { server }
        })
    }

    caddyServerList() {
        return http.get<CaddyServerInfo[]>('caddy/servers')
    }

    caddyServerInspect(id: string) {
        return http.get<CaddyServerDetail>(`caddy/server/${encodeURIComponent(id)}`)
    }

    caddyServerCreate(data: CaddyServerCreate) {
        return http.post<void>('caddy/server', data)
    }

    caddyServerUpdate(id: string, data: CaddyServerUpdate) {
        return http.put<void>(`caddy/server/${encodeURIComponent(id)}`, data)
    }

    caddyServerDelete(id: string) {
        return http.delete<void>(`caddy/server/${encodeURIComponent(id)}`)
    }

    caddyCertList() {
        return http.get<CaddyCert[]>('caddy/certs')
    }

    caddyCertCreate(data: CaddyCert) {
        return http.post<void>('caddy/cert', data)
    }

    caddyCertUpdate(key: string, data: CaddyCert) {
        return http.put<void>(`caddy/cert/${encodeURIComponent(key)}`, data)
    }

    caddyCertDelete(key: string) {
        return http.delete<void>(`caddy/cert/${encodeURIComponent(key)}`)
    }

    // ─── Caddy Basic Auth ───

    caddyBasicAuthList(server?: string) {
        return http.get<CaddyBasicAuthRoute[]>('caddy/basic-auth', { params: server ? { server } : {} })
    }

    caddyBasicAuthUserCreate(routeIndex: number, data: CaddyBasicAuthUserCreate, server?: string) {
        return http.post<void>(`caddy/basic-auth/${routeIndex}/users`, data, { params: server ? { server } : {} })
    }

    caddyBasicAuthSnapshot(server?: string) {
        return http.get<CaddyBasicAuthSnapshot>('caddy/basic-auth', {
            params: { server, snapshot: true }
        })
    }

    caddyBasicAuthUserDelete(routeIndex: number, username: string, server: string, revision: string) {
        return http.delete<void>(`caddy/basic-auth/${routeIndex}/users/${encodeURIComponent(username)}`, {
            params: { server, revision }
        })
    }

    caddyBasicAuthConfigUpdate(routeIndex: number, data: CaddyBasicAuthConfigUpdate, server?: string) {
        return http.put<void>(`caddy/basic-auth/${routeIndex}/config`, data, { params: server ? { server } : {} })
    }

    // ==================== Docker 服务相关 ====================

    // Docker 概览信息
    dockerInfo() {
        return http.get<DockerInfo>('docker/info', { timeout: 10_000 })
    }

    // 容器管理
    dockerContainerList(all = false, filters?: { id?: string[]; name?: string[] }, signal?: AbortSignal) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            params: { all, filters: filters && JSON.stringify(filters) }, signal, timeout: 10_000,
        })
    }

    dockerUnhealthyContainers(signal: AbortSignal) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            params: { all: true, filters: JSON.stringify({ health: ['unhealthy'] }) },
            signal, timeout: MONITOR_TIMEOUT, inlineErrors: true,
        })
    }

    dockerTerminalContainer(id: string) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            params: { all: true, filters: JSON.stringify({ id: [id] }) }, timeout: 10_000, inlineErrors: true,
        })
    }

    dockerContainerInspect(id: string) {
        return http.get<DockerContainerDetail>(`docker/container/${id}`)
    }

    dockerContainerAction(id: string, action: string) {
        return http.post<void>(`docker/container/${id}/action`, { action })
    }

    dockerContainerCreate(data: DockerContainerCreate, signal: AbortSignal, duringUpgrade = false, nodeId?: string) {
        return http.post<DockerContainerCreateResult>('docker/container', data, {
            timeout: 120_000,
            signal,
            ...upgradeTarget(nodeId),
            silentError: duringUpgrade ? isUpgradeSubmitDisconnect : undefined,
        })
    }

    dockerContainerStats(id: string, signal?: AbortSignal) {
        return http.get<DockerContainerStats>(`docker/container/${id}/stats`, { signal, timeout: 10_000 })
    }

    // ==================== 容器文件管理 ====================

    dockerContainerFileList(id: string, path: string) {
        return http.get<{ path: string; files: ContainerFileInfo[] }>(`docker/container/${id}/file/ls`, { params: { path } })
    }

    dockerContainerFileDownload(id: string, path: string, onProgress?: (percent: number) => void) {
        return httpBlob.get(`docker/container/${id}/file/download`, {
            params: { path },
            responseType: 'blob',
            ...remoteDownloadOptions(onProgress),
        })
    }

    dockerContainerFileDownloadURL(id: string, path: string, token = '') {
        const params = new URLSearchParams({ path })
        if (token) {
            params.set('token', token)
        }
        return absUrl(`docker/container/${id}/file/download?${params.toString()}`)
    }

    dockerContainerFileUpload(id: string, path: string, formData: FormData, onProgress?: (percent: number) => void, signal?: AbortSignal) {
        return http.post<void>(`docker/container/${id}/file/upload`, formData, {
            ...remoteUploadOptions(onProgress), params: { path }, signal,
        })
    }

    dockerContainerFileDelete(id: string, path: string, recursive = false) {
        return http.delete<void>(`docker/container/${id}/file/rm`, { params: { path, recursive: recursive || undefined } })
    }

    dockerContainerFileMkdir(id: string, path: string) {
        return http.post<void>(`docker/container/${id}/file/mkdir`, { path })
    }

    dockerContainerFileRename(id: string, oldPath: string, newPath: string) {
        return http.post<void>(`docker/container/${id}/file/rename`, { oldPath, newPath })
    }

    dockerContainerFileRead(id: string, path: string) {
        return http.get<{ content: string }>(`docker/container/${id}/file/read`, { params: { path } })
    }

    dockerContainerFileWrite(id: string, path: string, content: string, createOnly?: boolean) {
        return http.post<void>(`docker/container/${id}/file/write`, { path, content }, { params: { createOnly } })
    }

    dockerContainerFileChmod(id: string, path: string, mode: string) {
        return http.post<void>(`docker/container/${id}/file/chmod`, { path, mode })
    }

    composeDockerInspect(name: string, force = false) {
        return http.get<DockerContainerCompose>(`compose/docker/${name}`, { ...composeReadErrors, params: force ? { force: 'true' } : undefined })
    }

    composeHistoryList(target: ComposeDeployTarget, name: string) {
        return http.get<ComposeHistoryInfo[]>(`compose/${target}/${encodeURIComponent(name)}/history`, composeReadErrors)
    }

    composeHistoryInspect(target: ComposeDeployTarget, name: string, revision: string) {
        return http.get<ComposeConfigDetail>(`compose/${target}/${encodeURIComponent(name)}`, { ...composeReadErrors, params: { revision } })
    }

    // 镜像管理
    dockerImageList(all = false) {
        return http.get<DockerImageInfo[]>('docker/images', { params: { all } })
    }

    dockerImageInspect(id: string) {
        return http.get<DockerImageDetail>(`docker/image/${id}`)
    }

    dockerImageAction(id: string, action: string) {
        return http.post<void>(`docker/image/${id}/action`, { action })
    }

    dockerImageTag(id: string, repoTag: string) {
        return http.post<void>(`docker/image/${id}/tag`, { repoTag })
    }

    dockerImageSearch(name: string) {
        return http.get<DockerImageSearchResult[]>('docker/images/search', { params: { name } })
    }

    dockerImageBuild(dockerfile: string, tag = '') {
        return http.post<void>('docker/image/build', { dockerfile, tag })
    }

    dockerImagePrune(data: DockerImagePrune = {}) {
        return http.post<DockerImagePruneResult>('docker/image/prune', data)
    }

    dockerImagePush(image: string, registryUrl: string, namespace: string) {
        return http.post<void>('docker/image/push', { image, registryUrl, namespace })
    }

    dockerImagePull(image: string, registryUrl: string, namespace: string) {
        return http.post<void>('docker/image/pull', { image, registryUrl, namespace })
    }

    // 网络管理
    dockerNetworkList(signal?: AbortSignal) {
        return http.get<DockerNetworkInfo[]>('docker/networks', { signal, timeout: 10_000 })
    }

    dockerNetworkInspect(id: string) {
        return http.get<DockerNetworkDetail>(`docker/network/${id}`)
    }

    dockerNetworkAction(id: string, action: string) {
        return http.post<void>(`docker/network/${id}/action`, { action })
    }

    dockerNetworkCreate(data: DockerNetworkCreate) {
        return http.post('docker/network', data)
    }

    // 卷管理
    dockerVolumeList() {
        return http.get<DockerVolumeInfo[]>('docker/volumes')
    }

    dockerVolumeInspect(name: string) {
        return http.get<DockerVolumeDetail>(`docker/volume/${encodeURIComponent(name)}`)
    }

    dockerVolumeAction(name: string, action: string) {
        return http.post<void>(`docker/volume/${encodeURIComponent(name)}/action`, { action })
    }

    dockerVolumeCreate(data: DockerVolumeCreate) {
        return http.post('docker/volume', data)
    }

    // 镜像仓库管理
    dockerRegistryList() {
        return http.get<DockerRegistryInfo[]>('docker/registries')
    }

    dockerRegistryCreate(data: DockerRegistryUpsert) {
        return http.post<void>('docker/registry', data)
    }

    dockerRegistryUpdate(url: string, data: DockerRegistryUpsert) {
        return http.put<void>(`docker/registry?url=${encodeURIComponent(url)}`, data)
    }

    dockerRegistryDelete(url: string) {
        return http.delete<void>(`docker/registry?url=${encodeURIComponent(url)}`)
    }

    // ==================== Docker Swarm ====================

    swarmInfo() {
        return http.get<SwarmInfo>('swarm/info', { timeout: 10_000 })
    }

    swarmNodeList() {
        return http.get<SwarmNodeInfo[]>('swarm/nodes')
    }

    swarmMonitorNodes(signal: AbortSignal) {
        return http.get<SwarmNodeInfo[]>('swarm/nodes', { signal, timeout: 10_000, inlineErrors: true })
    }

    swarmJoinToken() {
        return http.get<{ worker: string; manager: string }>('swarm/token')
    }

    swarmNodeInspect(id: string) {
        return http.get<SwarmNodeDetail>(`swarm/node/${id}`)
    }

    swarmNodeLabelUpdate(id: string, data: SwarmNodeLabelUpdate) {
        return http.put<void>(`swarm/node/${id}/labels`, data)
    }

    swarmNodeAction(id: string, action: string) {
        return http.post<void>(`swarm/node/${id}/action`, { action })
    }

    swarmNodeServiceList(id: string) {
        return http.get<SwarmServiceInfo[]>(`swarm/node/${id}/services`)
    }

    // 服务管理
    swarmServiceList(signal?: AbortSignal) {
        return http.get<SwarmServiceInfo[]>('swarm/services', { signal, timeout: 10_000 })
    }

    swarmServiceInspect(id: string) {
        return http.get<SwarmServiceDetail>(`swarm/service/${id}`, { timeout: 10_000 })
    }

    swarmServiceAction(id: string, action: string, replicas?: number) {
        return http.post<void>(`swarm/service/${id}/action`, { action, replicas })
    }

    swarmServiceCreate(data: SwarmServiceCreate) {
        return http.post('swarm/service', data)
    }

    composeSwarmInspect(name: string, force = false) {
        return http.get<SwarmServiceCompose>(`compose/swarm/${name}`, { ...composeReadErrors, params: force ? { force: 'true' } : undefined })
    }

    swarmTaskList(serviceID?: string, options?: { signal?: AbortSignal; inlineErrors?: boolean }) {
        return http.get<SwarmTask[]>('swarm/tasks', {
            ...options, params: serviceID ? { serviceID } : undefined, timeout: 10_000,
        })
    }

    // ==================== Compose 部署 ====================

    composeDockerDeploy(data: ComposeDeploy) {
        return http.post<ComposeDeployResult>('compose/docker', this.composeDeployForm(data))
    }

    composeSwarmDeploy(data: ComposeDeploy) {
        return http.post<ComposeDeployResult>('compose/swarm', this.composeDeployForm(data))
    }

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

    composeDockerRedeploy(name: string, data: ComposeRedeploy) {
        return http.put<ComposeDeployResult>(`compose/docker/${name}`, data)
    }

    composeSwarmRedeploy(name: string, data: ComposeRedeploy) {
        return http.put<ComposeDeployResult>(`compose/swarm/${name}`, data)
    }

    // ==================== Local 本机管理 ====================

    localProcessList() {
        return http.get<SystemProcessList>('local/processes')
    }

    localProcessKill(pid: number, force = false) {
        return http.post<{ pid: number }>(`local/process/${pid}/kill`, { force })
    }

    // ==================== 监控指标 ====================

    metricsStatus(signal?: AbortSignal) {
        return http.get<MetricsSourceStatus[]>('metrics/status', { signal })
    }

    metricsGatewayUpdate(name: MetricsGatewayName, enabled: boolean) {
        return http.put<void>(`${name}/metrics`, { enabled })
    }

    // ==================== 监控查询 ====================

    monitorHostInspect(params: { since: 0 }, signal?: AbortSignal): Promise<{ payload?: MonitorHostRecord | null }>
    monitorHostInspect(params: { since: number }, signal?: AbortSignal): Promise<{ payload?: MonitorHostRecord[] }>
    monitorHostInspect(params: { since: number }, signal?: AbortSignal): Promise<{ payload?: MonitorHostRecord | MonitorHostRecord[] | null }> {
        return http.get<MonitorHostRecord | MonitorHostRecord[] | null>('monitor/host', { params, signal, timeout: 10_000 })
    }

    monitorContainerHistory(params: { id: string; name?: string; since: number }, options?: { signal?: AbortSignal; timeout?: number; inlineErrors?: boolean }) {
        return http.get<MonitorContainerRecord[]>('monitor/container', { ...options, params })
    }

    monitorContainerSample(id: string, signal: AbortSignal) {
        return http.get<MonitorContainerRecord | null>('monitor/container', {
            params: { id, since: 0 }, signal, timeout: MONITOR_TIMEOUT, inlineErrors: true,
        })
    }

    monitorContainerSnapshotInspect(signal: AbortSignal) {
        return http.get<ContainerSnapshotResult>('monitor/containers', { signal, timeout: 10_000, inlineErrors: true })
    }

    monitorApisixInspect(since: number, signal: AbortSignal) {
        return http.get<ApisixMonitorResult>('monitor/apisix', { params: { since }, signal, timeout: 10_000, inlineErrors: true })
    }

    monitorCaddyInspect(since: number, signal: AbortSignal) {
        return http.get<CaddyMonitorResult>('monitor/caddy', { params: { since }, signal, timeout: 10_000, inlineErrors: true })
    }

    monitorSwarmInspect(since: number, nodeId: string, signal: AbortSignal) {
        return http.get<SwarmResourcesResult>('monitor/swarm', {
            baseURL: nodePath(nodeId) + 'api/', params: { since }, signal, timeout: 10_000, inlineErrors: true,
        })
    }

    // ==================== Cron 计划任务 ====================

    cronTypeList() {
        return http.get<{ types: CronTypeInfo[] }>('cron/types')
    }

    cronJobList() {
        return http.get<CronJobList>('cron/jobs')
    }

    cronJobCreate(data: CronJobCreate) {
        return http.post<{ job: CronJob }>('cron/jobs', data)
    }

    cronJobUpdate(id: string, data: CronJobUpdate) {
        return http.put<{ job: CronJob }>(`cron/jobs/${id}`, data)
    }

    cronJobDelete(id: string) {
        return http.delete<void>(`cron/jobs/${id}`)
    }

    cronJobRun(id: string) {
        return http.post<void>(`cron/jobs/${id}/run`, {})
    }

    cronJobStatusPatch(id: string, enabled: boolean) {
        return http.patch<void>(`cron/jobs/${id}`, { enabled })
    }

    cronJobLogs(id: string, limit = 50, signal?: AbortSignal) {
        return http.get<CronJobLogList>(`cron/jobs/${id}/logs`, { params: { limit }, signal })
    }

    // ==================== SSH 凭据管理 ====================

    sshCredentialList() {
        return http.get<SSHCredentialInfo[]>('ssh/credentials')
    }

    sshCredentialCreate(data: SSHCredentialUpsert) {
        return http.post<SSHCredentialInfo>('ssh/credential', data)
    }

    sshCredentialUpdate(id: string, data: SSHCredentialUpsert) {
        return http.put<SSHCredentialInfo>(`ssh/credential/${id}`, data)
    }

    sshCredentialDelete(id: string) {
        return http.delete<void>(`ssh/credential/${id}`)
    }

    // ==================== SSH 主机管理 ====================

    sshHostList() {
        return http.get<SSHHostInfo[]>('ssh/hosts')
    }

    sshHostInspect(id: string) {
        return http.get<SSHHostInfo>(`ssh/host/${id}`)
    }

    sshHostCreate(data: SSHHostUpsert) {
        return http.post<SSHHostInfo>('ssh/host', data)
    }

    sshHostUpdate(id: string, data: SSHHostUpsert) {
        return http.put<SSHHostInfo>(`ssh/host/${id}`, data)
    }

    sshHostDelete(id: string) {
        return http.delete<void>(`ssh/host/${id}`)
    }

    // ==================== Node 节点管理 ====================

    nodeUpgradeProbe(id: string, signal: AbortSignal) {
        return http.get<BootstrapData>('overview/bootstrap', { ...upgradeTarget(id), signal, timeout: 10_000 })
    }

    nodeHostInspect(id: string, signal: AbortSignal) {
        return http.get<MonitorHostRecord | null>('monitor/host', {
            baseURL: nodePath(id) + 'api/', params: { since: 0 }, signal, timeout: MONITOR_TIMEOUT, inlineErrors: !!id,
        })
    }

    nodeContainerList(id: string, signal?: AbortSignal) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            baseURL: nodePath(id) + 'api/', params: { all: false }, signal, timeout: 5_000, inlineErrors: true,
        })
    }

    nodeNetworkList(id: string, signal?: AbortSignal) {
        return http.get<DockerNetworkInfo[]>('docker/networks', {
            baseURL: nodePath(id) + 'api/', signal, timeout: 5_000, inlineErrors: true,
        })
    }

    nodeList() {
        return http.get<NodeInfo[]>('node/nodes', { timeout: 10_000 })
    }

    nodeCreate(data: NodeCreate) {
        return http.post<NodeCreateResult>('node', data)
    }

    nodeUpdate(id: string, data: NodeUpdate) {
        return http.put<NodeInfo>(`node/${id}`, data)
    }

    nodeRevoke(id: string) {
        return http.post<void>(`node/${id}/revoke`)
    }

    nodeDelete(id: string) {
        return http.delete<void>(`node/${id}`)
    }

    nodePortMapUpdate(id: string, data: NodePortMapUpdate) {
        return http.put<NodeInfo>(`node/${id}/portmap`, data)
    }

    // ==================== SFTP 文件管理 ====================

    sftpList(hostId: string, path: string) {
        return http.get<SFTPListResult>(`sftp/${hostId}/ls`, { params: { path } })
    }

    sftpUpload(hostId: string, path: string, formData: FormData, onProgress?: (percent: number) => void, signal?: AbortSignal) {
        return http.post<void>(`sftp/${hostId}/upload`, formData, {
            ...remoteUploadOptions(onProgress), params: { path }, signal,
        })
    }

    sftpDownload(hostId: string, path: string, onProgress?: (percent: number) => void) {
        return httpBlob.get(`sftp/${hostId}/download`, {
            params: { path },
            responseType: 'blob',
            ...remoteDownloadOptions(onProgress),
        })
    }

    sftpDownloadURL(hostId: string, path: string, token = '') {
        const params = new URLSearchParams({ path })
        if (token) {
            params.set('token', token)
        }
        return absUrl(`sftp/${hostId}/download?${params.toString()}`)
    }

    sftpDelete(hostId: string, path: string, recursive = false) {
        return http.delete<void>(`sftp/${hostId}/rm`, { params: { path, recursive: recursive || undefined } })
    }

    sftpMkdir(hostId: string, data: SFTPMkdir) {
        return http.post<void>(`sftp/${hostId}/mkdir`, data)
    }

    sftpRename(hostId: string, data: SFTPRename) {
        return http.post<void>(`sftp/${hostId}/rename`, data)
    }

    // ─── SFTP 文件操作 ───
    sftpFileChmod(hostId: string, data: SFTPChmod) {
        return http.post<void>(`sftp/${hostId}/chmod`, data)
    }

    sftpRead(hostId: string, path: string) {
        return http.get<{ content: string }>(`sftp/${hostId}/read`, { params: { path } })
    }

    sftpWrite(hostId: string, data: SFTPWrite, createOnly?: boolean) {
        return http.post<void>(`sftp/${hostId}/write`, data, { params: { createOnly } })
    }

    sftpDirSize(hostId: string, path: string) {
        return http.get<{ path: string; size: number }>(`sftp/${hostId}/dir-size`, { params: { path } })
    }
}

// 导出单例实例
export default new ApiService()
