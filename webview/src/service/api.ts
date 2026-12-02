import type { AxiosRequestConfig } from 'axios'

import { nodePath } from '@/helper/node'

import { http, httpBlob, absUrl } from './client'
import type { HttpRequestConfig } from './client'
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
    SwarmDeploymentService,
    SwarmServiceDetail,
    SwarmTask,
    SwarmCreateService,
    SwarmServiceCompose,
    // Compose
    ComposeConfigDetail,
    ComposeDeployTarget,
    ComposeHistoryInfo,
    ComposeDeployResult,
    ComposeDeploy,
    ComposeRedeploy,
    ComposeRedeployPreview,
    // Metrics
    MetricsGatewayName,
    MetricsSourceStatus,
    ApisixMonitorResult,
    CaddyMonitorResult,
    // Cron
    CronJob,
    CronJobCreate,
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

// API 服务类，统一管理所有 API 请求
class ApiService {
    // ==================== Overview 系统概览 ====================

    overviewBootstrap(config?: AxiosRequestConfig) {
        return http.get<BootstrapData>('overview/bootstrap', config)
    }

    overviewVersion(config?: AxiosRequestConfig) {
        return http.get<SystemVersionInfo>('overview/version', config)
    }

    overviewUpgrade(config?: AxiosRequestConfig) {
        return http.post('overview/upgrade', {}, config)
    }

    // ==================== System 系统相关 ====================

    systemConfig(config?: HttpRequestConfig) {
        return http.get<AllConfig | SystemConfigResult>('system/config', {
            ...config,
            params: { stored: true },
        })
    }

    systemConfigUpdate(data: Partial<AllConfig> & { baseRevision?: string }) {
        return http.put<SystemConfigUpdateResult>('system/config', data)
    }

    systemAuditLogs(params?: { username?: string; limit?: number }) {
        return http.get<AuditLog[]>('system/audit/logs', { params })
    }

    // ==================== Copilot 接口目录 ====================

    copilotCatalog(params?: { tag?: string; q?: string; path?: string; method?: string }, signal?: AbortSignal) {
        return http.get('copilot/catalog', { params, signal })
    }

    // ==================== Account 账户相关 ====================

    accountLogin(data: AuthLogin) {
        return http.post<AuthLoginResult>('account/login', data)
    }

    accountOIDCExchange(data: OIDCExchange) {
        return http.post<AuthLoginResult>('account/oidc/exchange', data)
    }

    accountRouteList() {
        return http.get<Route[]>('account/routes')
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

    accountPasskeyListCredentials() {
        return http.get<PasskeyCredential[]>('account/passkey/credentials')
    }

    accountPasskeyRenameCredential(credentialId: string, displayName: string) {
        return http.put<void>(`account/passkey/credential/${credentialId}`, { displayName })
    }

    accountPasskeyDeleteCredential(credentialId: string) {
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

    filerMkdir(path: string, config?: AxiosRequestConfig) {
        return http.post<void>('filer/dir', { path }, config)
    }

    filerCreate(path: string, content = '', createOnly?: boolean) {
        return http.post<void>('filer/file', { path, content }, { params: { createOnly } })
    }

    filerRead(path: string) {
        return http.get<FilerRead>('filer/file', { params: { path } })
    }

    filerModify(path: string, content: string) {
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

    filerUpload(formData: FormData, config: AxiosRequestConfig = {}) {
        return http.post<void>('filer/upload', formData, {
            headers: {
                'Content-Type': 'multipart/form-data'
            },
            ...config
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
    apisixRouteList() {
        return http.get<ApisixRoute[]>('apisix/routes')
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

    apisixRouteStatus(id: string, status: number) {
        return http.patch<void>(`apisix/route/${id}/status`, { status })
    }

    apisixRouteDelete(id: string) {
        return http.delete<void>(`apisix/route/${id}`)
    }

    // Consumer 管理
    apisixConsumerList() {
        return http.get<ApisixConsumer[]>('apisix/consumers')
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
    apisixWhitelistInspect() {
        return http.get<ApisixRoute[]>('apisix/whitelist')
    }

    apisixWhitelistCreate(payload: ApisixWhitelistCreate) {
        return http.post<ApisixRoute>('apisix/whitelist', payload)
    }

    apisixWhitelistUserCreate(payload: ApisixWhitelistUserCreate) {
        return http.post<ApisixRoute>('apisix/whitelist/user', payload)
    }

    // PluginConfig 管理
    apisixPluginConfigList() {
        return http.get<ApisixPluginConfig[]>('apisix/plugin-configs')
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
    apisixUpstreamList() {
        return http.get<ApisixUpstream[]>('apisix/upstreams')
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
    apisixSSLList() {
        return http.get<ApisixSSL[]>('apisix/ssls')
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
        return http.get<CaddyInfo>('caddy/info')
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
        return http.get<DockerInfo>('docker/info')
    }

    // 容器管理
    dockerContainerList(all = false, filters?: { id?: string[]; name?: string[]; health?: string[] }, config?: HttpRequestConfig) {
        return http.get<DockerContainerInfo[]>('docker/containers', {
            ...config,
            params: { all, filters: filters && JSON.stringify(filters) }
        })
    }

    dockerContainerInspect(id: string) {
        return http.get<DockerContainerDetail>(`docker/container/${id}`)
    }

    dockerContainerAction(id: string, action: string) {
        return http.post<void>(`docker/container/${id}/action`, { action })
    }

    dockerContainerCreate(data: DockerContainerCreate, config?: AxiosRequestConfig) {
        return http.post<DockerContainerCreateResult>('docker/container', data, config)
    }

    dockerContainerLogs(id: string, tail = '100', signal?: AbortSignal) {
        return http.get<{ logs: string[] }>(`docker/container/${id}/logs`, { params: { tail }, signal })
    }

    dockerContainerStats(id: string) {
        return http.get<DockerContainerStats>(`docker/container/${id}/stats`)
    }

    // ==================== 容器文件管理 ====================

    dockerContainerFileLs(id: string, path: string) {
        return http.get<{ path: string; files: ContainerFileInfo[] }>(`docker/container/${id}/file/ls`, { params: { path } })
    }

    dockerContainerFileDownload(id: string, path: string, onProgress?: (percent: number) => void) {
        return httpBlob.get(`docker/container/${id}/file/download`, {
            params: { path },
            responseType: 'blob',
            onDownloadProgress: onProgress
                ? (e) => {
                    if (e.total) {
                        onProgress(Math.round((e.loaded / e.total) * 100))
                    }
                }
                : undefined,
        })
    }

    dockerContainerFileDownloadURL(id: string, path: string, token = '') {
        const params = new URLSearchParams({ path })
        if (token) {
            params.set('token', token)
        }
        return absUrl(`docker/container/${id}/file/download?${params.toString()}`)
    }

    dockerContainerFileUpload(id: string, path: string, formData: FormData, onProgress?: (percent: number) => void, config: AxiosRequestConfig = {}) {
        return http.post<void>(`docker/container/${id}/file/upload`, formData, {
            ...config,
            params: { ...config.params, path },
            headers: { ...config.headers, 'Content-Type': 'multipart/form-data' },
            onUploadProgress: onProgress
                ? (e) => {
                    if (e.total) {
                        onProgress(Math.floor((e.loaded / e.total) * 100))
                    }
                }
                : undefined,
        })
    }

    dockerContainerFileRemove(id: string, path: string, recursive = false) {
        return http.delete<void>(`docker/container/${id}/file/rm`, { params: { path, recursive: recursive || undefined } })
    }

    dockerContainerFileMkdir(id: string, path: string, config?: AxiosRequestConfig) {
        return http.post<void>(`docker/container/${id}/file/mkdir`, { path }, config)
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
        return http.get<DockerContainerCompose>(`compose/docker/${name}`, { params: force ? { force: 'true' } : undefined })
    }

    composeHistoryList(target: ComposeDeployTarget, name: string) {
        return http.get<ComposeHistoryInfo[]>(`compose/${target}/${encodeURIComponent(name)}/history`)
    }

    composeHistoryInspect(target: ComposeDeployTarget, name: string, revision: string) {
        return http.get<ComposeConfigDetail>(`compose/${target}/${encodeURIComponent(name)}`, { params: { revision } })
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
    dockerNetworkList() {
        return http.get<DockerNetworkInfo[]>('docker/networks')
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
        return http.get<SwarmInfo>('swarm/info')
    }

    swarmNodeList(config?: HttpRequestConfig) {
        return http.get<SwarmNodeInfo[]>('swarm/nodes', config)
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
    swarmServiceList() {
        return http.get<SwarmServiceInfo[]>('swarm/services')
    }

    swarmServiceInspect(id: string, deployment?: SwarmDeploymentService, signal?: AbortSignal) {
        return http.get<SwarmServiceDetail>(`swarm/service/${encodeURIComponent(id)}`, deployment ? {
            params: {
                deployment: deployment.token,
                waitForUpdate: deployment.waitForUpdate ? 'true' : undefined,
                previousUpdate: deployment.previousUpdate || undefined,
                previousToken: deployment.previousToken || undefined,
            },
            inlineErrors: true,
            timeout: 10000,
            signal,
        } : undefined)
    }

    swarmServiceAction(id: string, action: string, replicas?: number) {
        return http.post<void>(`swarm/service/${id}/action`, { action, replicas })
    }

    swarmServiceCreate(data: SwarmCreateService) {
        return http.post('swarm/service', data)
    }

    composeSwarmInspect(name: string, force = false) {
        return http.get<SwarmServiceCompose>(`compose/swarm/${name}`, { params: force ? { force: 'true' } : undefined })
    }

    swarmServiceLogs(id: string, tail = '100', signal?: AbortSignal) {
        return http.get<{ logs: string[] }>(`swarm/service/${id}/logs`, { params: { tail }, signal })
    }

    swarmTaskList(serviceID = '', config?: HttpRequestConfig) {
        return http.get<SwarmTask[]>('swarm/tasks', { ...config, params: serviceID ? { serviceID } : {} })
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

    composeRedeployPreview(target: ComposeDeployTarget, name: string, data: ComposeRedeploy) {
        return http.post<ComposeRedeployPreview>(`compose/${target}/${name}/preview`, data)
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

    monitorHostInspect(params: { since: 0 }, config?: HttpRequestConfig): Promise<{ payload?: MonitorHostRecord | null }>
    monitorHostInspect(params?: { since?: number }, config?: HttpRequestConfig): Promise<{ payload?: MonitorHostRecord[] }>
    monitorHostInspect(params?: { since?: number }, config?: HttpRequestConfig): Promise<{ payload?: MonitorHostRecord | MonitorHostRecord[] | null }> {
        return http.get<MonitorHostRecord | MonitorHostRecord[] | null>('monitor/host', { ...config, params })
    }

    monitorContainerInspect(params: { id: string; since: 0 }, config?: HttpRequestConfig): Promise<{ payload?: MonitorContainerRecord | null }>
    monitorContainerInspect(params: { id: string; name?: string; since?: number }, config?: HttpRequestConfig): Promise<{ payload?: MonitorContainerRecord[] }>
    monitorContainerInspect(params: { id: string; name?: string; since?: number }, config?: HttpRequestConfig): Promise<{ payload?: MonitorContainerRecord | MonitorContainerRecord[] | null }> {
        return http.get<MonitorContainerRecord | MonitorContainerRecord[] | null>('monitor/container', { ...config, params })
    }

    monitorContainersInspect(config?: HttpRequestConfig) {
        return http.get<ContainerSnapshotResult>('monitor/containers', config)
    }

    monitorApisixInspect(since = 0, config?: HttpRequestConfig) {
        return http.get<ApisixMonitorResult>('monitor/apisix', { ...config, params: { since } })
    }

    monitorCaddyInspect(since = 0, config?: HttpRequestConfig) {
        return http.get<CaddyMonitorResult>('monitor/caddy', { ...config, params: { since } })
    }

    monitorSwarmInspect(since = 0, config?: HttpRequestConfig) {
        return http.get<SwarmResourcesResult>('monitor/swarm', { ...config, params: { since } })
    }

    // ==================== Cron 计划任务 ====================

    cronTypes() {
        return http.get<{ types: CronTypeInfo[] }>('cron/types')
    }

    cronJobList() {
        return http.get<CronJobList>('cron/jobs')
    }

    cronJobCreate(data: CronJobCreate) {
        return http.post<{ job: CronJob }>('cron/jobs', data)
    }

    cronJobUpdate(id: string, data: CronJobCreate) {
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

    cronJobLogs(id: string, limit = 50) {
        return http.get<CronJobLogList>(`cron/jobs/${id}/logs`, { params: { limit } })
    }

    // ==================== SSH 凭据管理 ====================

    sshCredentialList() {
        return http.get<SSHCredentialInfo[]>('ssh/credentials')
    }

    sshCredentialInspect(id: string) {
        return http.get<SSHCredentialInfo>(`ssh/credential/${id}`)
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

    nodeHostSample(id: string, signal: AbortSignal) {
        return this.monitorHostInspect({ since: 0 }, {
            baseURL: nodePath(id) + 'api/',
            signal,
            timeout: 5000,
            inlineErrors: !!id
        })
    }

    nodeList() {
        return http.get<NodeInfo[]>('node/nodes')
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

    sftpUpload(hostId: string, path: string, formData: FormData, onProgress?: (percent: number) => void, config: AxiosRequestConfig = {}) {
        return http.post<void>(`sftp/${hostId}/upload`, formData, {
            ...config,
            params: { ...config.params, path },
            headers: { ...config.headers, 'Content-Type': 'multipart/form-data' },
            onUploadProgress: onProgress
                ? (e) => {
                    if (e.total) {
                        onProgress(Math.floor((e.loaded / e.total) * 100))
                    }
                }
                : undefined,
        })
    }

    sftpDownload(hostId: string, path: string, onProgress?: (percent: number) => void) {
        return httpBlob.get(`sftp/${hostId}/download`, {
            params: { path },
            responseType: 'blob',
            onDownloadProgress: onProgress
                ? (e) => {
                    if (e.total) {
                        onProgress(Math.round((e.loaded / e.total) * 100))
                    }
                }
                : undefined,
        })
    }

    sftpDownloadURL(hostId: string, path: string, token = '') {
        const params = new URLSearchParams({ path })
        if (token) {
            params.set('token', token)
        }
        return absUrl(`sftp/${hostId}/download?${params.toString()}`)
    }

    sftpRemove(hostId: string, path: string, recursive = false) {
        return http.delete<void>(`sftp/${hostId}/rm`, { params: { path, recursive: recursive || undefined } })
    }

    sftpMkdir(hostId: string, data: SFTPMkdir, config?: AxiosRequestConfig) {
        return http.post<void>(`sftp/${hostId}/mkdir`, data, config)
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
