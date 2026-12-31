import { usePortal } from '@/stores'

import api from '@/service/api'
import { COMPOSE_PROJECT_LABEL } from '@/service/types'
import type {
    DockerContainerInfo,
    DockerNetworkInfo,
    NodeInfo,
    SwarmServiceInfo,
    SwarmServicePort,
} from '@/service/types'

// ─── 类型定义 ───

export type UpstreamTargetKind =
    | 'local_container'
    | 'swarm_service'
    | 'remote_overlay'
    | 'portmap'
    | 'remote_unreachable'

export type UpstreamTargetFilter = 'all' | 'local' | 'swarm' | `remote:${string}` | 'portmap'

export interface UpstreamPortOption {
    port: string
    proto: string
    forwardName?: string
}

interface ParsedDockerPort {
    privatePort: string
    publicPort?: string
    bindIP?: string
    proto: string
}

interface SharedOverlayNetwork {
    id: string
    localName: string
    remoteName: string
}

interface RemoteNodeSnapshot {
    nodeId: string
    nodeName: string
    containers: DockerContainerInfo[]
    networks: DockerNetworkInfo[]
}

export interface UpstreamTarget {
    key: string
    kind: UpstreamTargetKind
    selectable: boolean
    host: string
    defaultPort: string
    ports: UpstreamPortOption[]
    publishesExternalWebPort?: boolean
    title: string
    subtitle: string
    nodeId: string
    nodeName?: string
    image?: string
    networks?: string[]
    /** 远端容器所在的共享 Overlay，按网络 ID 匹配后使用网关所在节点的名称。 */
    sharedOverlayNames?: string[]
    composeProject?: string
    state?: string
    conflict?: boolean
    disabledReason?: string
    searchText: string
}

interface UpstreamTargetCatalog {
    targets: UpstreamTarget[]
    remoteLoading: boolean
}

interface BuildUpstreamTargetsInput {
    currentNodeId: string
    localContainers: DockerContainerInfo[]
    localNetworks: DockerNetworkInfo[]
    swarmServices: SwarmServiceInfo[]
    nodes: NodeInfo[]
    remoteSnapshots: RemoteNodeSnapshot[]
}

// ─── 端口解析 ───

// 解析 Docker 端口文本，格式不合法时返回 null。
export function parseDockerPort(raw: string): ParsedDockerPort | null {
    const trimmed = raw.trim()
    if (!trimmed) {
        return null
    }
    const [body, proto = 'tcp'] = trimmed.split('/')
    if (!body) {
        return null
    }
    // Docker 端口格式：[ip:]publicPort:privatePort 或 privatePort
    // IPv6 通配地址可能为 :::8080:80，从末尾提取数值段避免被冒号干扰
    const parts = body.split(':')
    const privatePort = parts[parts.length - 1]
    if (!privatePort || !/^\d+$/.test(privatePort)) {
        return null
    }
    const parsed: ParsedDockerPort = { privatePort, proto: proto || 'tcp' }
    if (parts.length >= 2) {
        const publicPort = parts[parts.length - 2]
        if (publicPort && /^\d+$/.test(publicPort)) {
            parsed.publicPort = publicPort
            if (parts.length >= 3) {
                const bindIP = parts.slice(0, -2).join(':')
                if (bindIP) {
                    parsed.bindIP = bindIP
                }
            }
        }
    }
    return parsed
}

// 汇总容器端口，并判断是否对外发布 80 或 443。
export function parseContainerPorts(rawPorts: string[] = []) {
    const portsByKey = new Map<string, UpstreamPortOption>()
    let publishesExternalWebPort = false
    for (const raw of rawPorts) {
        const parsed = parseDockerPort(raw)
        if (!parsed) {
            continue
        }
        const { privatePort: port, publicPort, bindIP, proto } = parsed
        portsByKey.set(`${port}/${proto}`, { port, proto })

        // 仅发布到非回环地址的 80/443 TCP 才视为对外暴露。
        if (publishesExternalWebPort || proto !== 'tcp') {
            continue
        }
        if (publicPort !== '80' && publicPort !== '443') {
            continue
        }
        if (bindIP === '::1' || bindIP?.startsWith('127.')) {
            continue
        }
        publishesExternalWebPort = true
    }
    const ports = [...portsByKey.values()].sort((a, b) => Number(a.port) - Number(b.port) || a.proto.localeCompare(b.proto))
    return { ports, publishesExternalWebPort }
}

// 汇总 Swarm 服务端口，优先使用容器内端口并去重。
export function parseSwarmServicePorts(ports: SwarmServicePort[] = []): UpstreamPortOption[] {
    const seen = new Set<string>()
    const result: UpstreamPortOption[] = []
    for (const item of ports || []) {
        const portNum = item.targetPort > 0 ? item.targetPort : item.publishedPort
        if (!portNum || portNum <= 0) {
            continue
        }
        const port = String(portNum)
        const proto = (item.protocol || 'tcp').toLowerCase()
        const key = `${port}/${proto}`
        if (seen.has(key)) {
            continue
        }
        seen.add(key)
        result.push({ port, proto })
    }
    return result.sort((a, b) => Number(a.port) - Number(b.port) || a.proto.localeCompare(b.proto))
}

// ─── 共享 Overlay 网络匹配 ───

// 按网络 ID 找出两个节点共用的 overlay 网络，以远程网络名为键。
export function findSharedOverlays(
    localNetworks: DockerNetworkInfo[],
    remoteNetworks: DockerNetworkInfo[]
): Map<string, SharedOverlayNetwork> {
    const localById = new Map<string, DockerNetworkInfo>()
    for (const net of localNetworks) {
        if (net.driver === 'overlay' && net.id) {
            localById.set(net.id, net)
        }
    }
    const shared = new Map<string, SharedOverlayNetwork>()
    for (const net of remoteNetworks) {
        if (net.driver !== 'overlay' || !net.id) {
            continue
        }
        const local = localById.get(net.id)
        if (!local) {
            continue
        }
        shared.set(net.name, {
            id: net.id,
            localName: local.name,
            remoteName: net.name,
        })
    }
    return shared
}

// ─── 目标聚合与重名冲突检测 ───

// 汇总本机容器、Swarm 服务、远程容器和端口转发，生成可选上游。
export function buildUpstreamTargets(input: BuildUpstreamTargetsInput): UpstreamTarget[] {
    const {
        currentNodeId,
        localContainers,
        localNetworks,
        swarmServices,
        nodes,
        remoteSnapshots,
    } = input

    const runningLocal = localContainers.filter(c => c.state === 'running')
    const localOverlayByName = new Map<string, string>()
    for (const net of localNetworks) {
        if (net.driver === 'overlay' && net.id) {
            localOverlayByName.set(net.name, net.id)
        }
    }

    const remoteSharedMaps = remoteSnapshots.map(snap => ({
        snap,
        sharedMap: findSharedOverlays(localNetworks, snap.networks),
    }))

    // 仅在真正被当前节点与至少一个远程节点共享的 overlay 网络上检测重名冲突
    const sharedOverlayIds = new Set<string>()
    for (const { sharedMap } of remoteSharedMaps) {
        for (const info of sharedMap.values()) {
            sharedOverlayIds.add(info.id)
        }
    }

    const nameOwners = new Map<string, Set<string>>()
    const recordOwner = (overlayId: string, containerName: string, ownerNodeId: string) => {
        if (!sharedOverlayIds.has(overlayId) || !containerName) {
            return
        }
        const key = `${overlayId}::${containerName}`
        let owners = nameOwners.get(key)
        if (!owners) {
            owners = new Set<string>()
            nameOwners.set(key, owners)
        }
        owners.add(ownerNodeId)
    }

    for (const c of runningLocal) {
        for (const netName of c.networks || []) {
            const overlayId = localOverlayByName.get(netName)
            if (overlayId) {
                recordOwner(overlayId, c.name, currentNodeId)
            }
        }
    }
    for (const { snap, sharedMap } of remoteSharedMaps) {
        for (const c of snap.containers) {
            if (c.state !== 'running') {
                continue
            }
            for (const netName of c.networks || []) {
                const shared = sharedMap.get(netName)
                if (shared) {
                    recordOwner(shared.id, c.name, snap.nodeId)
                }
            }
        }
    }

    const isConflict = (overlayId: string | undefined, containerName: string): boolean => {
        if (!overlayId || !containerName) {
            return false
        }
        const owners = nameOwners.get(`${overlayId}::${containerName}`)
        return !!owners && owners.size > 1
    }

    const targets: UpstreamTarget[] = []

    // 1. 本机容器按实例去重，网络仅用于筛选，不改变上游地址。
    for (const c of runningLocal) {
        const { ports, publishesExternalWebPort } = parseContainerPorts(c.ports)
        const composeProject = c.labels?.[COMPOSE_PROJECT_LABEL] || undefined
        const networks = c.networks || []
        const subtitleParts = [c.state, c.id]
        if (composeProject) {
            subtitleParts.push(composeProject)
        }
        targets.push({
            key: `local:${c.id}`,
            kind: 'local_container',
            selectable: true,
            host: c.name,
            defaultPort: ports[0]?.port || '',
            ports,
            publishesExternalWebPort,
            title: c.name,
            subtitle: subtitleParts.join(' · '),
            nodeId: currentNodeId,
            image: c.image,
            networks,
            composeProject,
            state: c.state,
            conflict: networks.some(net => isConflict(localOverlayByName.get(net), c.name)),
            searchText: [c.name, c.id, ...networks, composeProject || ''].join(' ').toLowerCase(),
        })
    }

    // 2. Swarm 服务
    const sortedServices = [...swarmServices].sort((a, b) => a.name.localeCompare(b.name))
    for (const svc of sortedServices) {
        const ports = parseSwarmServicePorts(svc.ports)
        const defaultPort = ports[0]?.port || ''
        const networkText = svc.networks?.join(', ') || ''
        const replicaText = svc.mode === 'global'
            ? `global · ${svc.runningTasks}`
            : `${svc.runningTasks}/${svc.replicas ?? 0}`
        const subtitleParts = [replicaText]
        if (networkText) {
            subtitleParts.push(networkText)
        }
        targets.push({
            key: `swarm:${svc.id}`,
            kind: 'swarm_service',
            selectable: true,
            host: svc.name,
            defaultPort,
            ports,
            title: svc.name,
            subtitle: subtitleParts.join(' · '),
            nodeId: currentNodeId,
            networks: svc.networks,
            searchText: [svc.name, svc.id, svc.image, networkText].join(' ').toLowerCase(),
        })
    }

    // 3. 远程节点容器（非 Swarm 管理的 Compose / docker run 容器排在前面）
    for (const { snap, sharedMap } of remoteSharedMaps) {
        const sortedContainers = [...snap.containers]
            .filter(c => c.state === 'running')
            .sort((a, b) => {
                if (Boolean(a.isSwarm) !== Boolean(b.isSwarm)) {
                    return a.isSwarm ? 1 : -1
                }
                return a.name.localeCompare(b.name)
            })
        for (const c of sortedContainers) {
            const matched: SharedOverlayNetwork[] = []
            for (const netName of c.networks || []) {
                const info = sharedMap.get(netName)
                if (info && !matched.some(m => m.id === info.id)) {
                    matched.push(info)
                }
            }
            const composeProject = c.labels?.[COMPOSE_PROJECT_LABEL] || undefined
            const networks = c.networks || []
            const searchText = [c.name, c.id, snap.nodeName, ...networks, ...matched.map(m => m.localName), composeProject].join(' ').toLowerCase()
            if (matched.length > 0) {
                const { ports } = parseContainerPorts(c.ports)
                const defaultPort = ports[0]?.port || ''
                const conflict = matched.some(m => isConflict(m.id, c.name))
                const subtitleParts = [c.state, c.id]
                if (composeProject) {
                    subtitleParts.push(composeProject)
                }
                targets.push({
                    key: `remote:${snap.nodeId}:${c.id}`,
                    kind: 'remote_overlay',
                    selectable: true,
                    host: c.name,
                    defaultPort,
                    ports,
                    title: c.name,
                    subtitle: subtitleParts.join(' · '),
                    nodeId: snap.nodeId,
                    nodeName: snap.nodeName,
                    networks,
                    sharedOverlayNames: matched.map(m => m.localName),
                    composeProject,
                    state: c.state,
                    conflict,
                    searchText,
                })
            } else {
                const missing = !localNetworks.length || !snap.networks.length || !networks.length
                const disabledReason = missing ? '网络信息不足' : sharedMap.size === 0 ? '未与当前节点共享 overlay 网络' : '未加入共享网络'
                const subtitleParts = [snap.nodeName]
                if (composeProject) {
                    subtitleParts.push(composeProject)
                }
                targets.push({
                    key: `unreachable:${snap.nodeId}:${c.id}`,
                    kind: 'remote_unreachable',
                    selectable: false,
                    host: '',
                    defaultPort: '',
                    ports: [],
                    title: c.name,
                    subtitle: subtitleParts.join(' · '),
                    nodeId: snap.nodeId,
                    nodeName: snap.nodeName,
                    networks,
                    composeProject,
                    state: c.state,
                    disabledReason,
                    searchText,
                })
            }
        }
    }

    // 4. 端口转发规则（仅中控视角）
    if (currentNodeId === '') {
        const selfContainer = runningLocal.find(c => c.isSelf)
        for (const node of nodes) {
            for (const rule of node.portmaps || []) {
                if (rule.proto !== 'tcp') {
                    continue
                }
                const bind = (rule.bind || '').trim()
                let host = bind
                if (bind === '' || bind === '127.0.0.1') {
                    host = '127.0.0.1'
                } else if (bind === '::1') {
                    host = '::1'
                } else if ((bind === '0.0.0.0' || bind === '::') && selfContainer?.name) {
                    host = selfContainer.name
                } else if (bind === '0.0.0.0') {
                    host = '127.0.0.1'
                } else if (bind === '::') {
                    host = '::1'
                }
                const port = String(rule.listen)
                const title = rule.name ? `${node.name} · ${rule.name}` : `${node.name} · :${port}`
                const subtitle = `${host}:${port} → ${rule.target}`
                targets.push({
                    key: `portmap:${node.id}:${rule.proto}:${bind || '127.0.0.1'}:${port}`,
                    kind: 'portmap',
                    selectable: true,
                    host,
                    defaultPort: port,
                    ports: [{ port, proto: 'tcp', forwardName: title }],
                    title,
                    subtitle,
                    nodeId: node.id,
                    nodeName: node.name,
                    searchText: [node.name, rule.name || '', host, port, rule.target].join(' ').toLowerCase(),
                })
            }
        }
    }

    return targets
}

export type UpstreamGateway = 'caddy' | 'apisix'

// 镜像和端口只用于建议比对对象，不能据此认定实际的网关实例。
export function suggestGatewayContainer(targets: UpstreamTarget[], gateway: UpstreamGateway) {
    let firstMatch: UpstreamTarget | undefined
    for (const target of targets) {
        if (target.kind !== 'local_container' || !target.image) {
            continue
        }
        // 取镜像名与 tag（isrvd 一体化镜像用 tag 区分网关），按分隔符拆词后精确匹配。
        const reference = target.image.split('@', 1)[0]
        const [name, tag = ''] = reference.slice(reference.lastIndexOf('/') + 1).toLowerCase().split(':')
        const nameMatches = name.split(/[._-]/).includes(gateway)
        const isIsrvdVariant = name === 'isrvd' && tag.split(/[._-]/).includes(gateway)
        if (!nameMatches && !isIsrvdVariant) {
            continue
        }
        if (target.publishesExternalWebPort) {
            return target
        }
        firstMatch ??= target
    }
    return firstMatch
}

// 只比较已知的网络归属。系统网络不能作为按容器名访问的依据。
const systemNetworks = new Set(['bridge', 'host', 'none', 'ingress', 'docker_gwbridge'])

// 比较网关与目标的网络，区分自定义网络、系统网络和无法判断的情况。
export function compareGatewayNetworks(gateway: UpstreamTarget, target: UpstreamTarget) {
    const names = target.kind === 'remote_overlay' ? target.sharedOverlayNames : target.networks
    const mode = gateway.networks?.find(name => name === 'host' || name === 'none')
    if (mode) {
        return { kind: 'mode', mode } as const
    }
    if (!gateway.networks?.length || !names?.length) {
        return { kind: 'unknown' } as const
    }
    const common = gateway.networks.filter(name => names.includes(name)).sort()
    const custom = common.filter(name => !systemNetworks.has(name))
    if (custom.length) {
        return { kind: 'shared', names: custom } as const
    }
    return common.length ? { kind: 'system', names: common } as const : { kind: 'separate' } as const
}

// 网关按 Host 解析名称。即使两个目标分别在不同网络上，网关也可能同时看到它们。
export function gatewayNameConflicts(gateway: UpstreamTarget | undefined, targets: UpstreamTarget[]): Set<string> {
    const conflicts = new Set<string>()
    if (!gateway) {
        return conflicts
    }
    const firstKey = new Map<string, string>()
    for (const target of targets) {
        if (!target.selectable || !target.host || target.kind === 'portmap') {
            continue
        }
        if (compareGatewayNetworks(gateway, target).kind !== 'shared') {
            continue
        }
        const name = target.host.toLowerCase()
        const first = firstKey.get(name)
        if (!first) {
            firstKey.set(name, target.key)
        } else if (first !== target.key) {
            conflicts.add(first)
            conflicts.add(target.key)
        }
    }
    return conflicts
}

// 返回主机名对应目标的可选端口。
export function findTargetPortsByHost(
    targets: UpstreamTarget[],
    host: string,
    selectedKey?: string
): UpstreamPortOption[] {
    const trimmed = host.trim()
    if (!trimmed) {
        return []
    }
    const matches = targets.filter(t => t.selectable && t.host === trimmed)
    const selected = matches.find(t => t.key === selectedKey)
    if (selected && selected.kind !== 'portmap') {
        return selected.ports
    }
    // 多条转发可共用一个监听地址。即使已选中某条，也保留同地址的其他端口供改选。
    const forwarded = matches.filter(t => t.kind === 'portmap').flatMap(t => t.ports)
    return forwarded.length ? forwarded : matches[0]?.ports ?? []
}

// 返回主机名对应目标的默认端口，无法确定时为空。
export function defaultPortForHost(targets: UpstreamTarget[], host: string): string {
    // 手填监听地址不能确定转发规则。转发端口只在明确选择某一条规则时回填。
    const trimmed = host.trim()
    return targets.find(t => t.selectable && t.kind !== 'portmap' && t.host === trimmed)?.defaultPort ?? ''
}

// ─── 远程快照缓存与渐进式加载 ───

// 远程节点数据的缓存时间
const CACHE_TTL_MS = 15_000
// 同时查询的远程节点数
const REMOTE_CONCURRENCY = 6

interface CachedRemoteEntry {
    expiresAt: number
    containers: DockerContainerInfo[]
    networks: DockerNetworkInfo[]
}

// 按节点缓存的远程数据
const remoteSnapshotCache = new Map<string, CachedRemoteEntry>()

// 清空远程节点快照缓存。
export function clearUpstreamTargetCache() {
    remoteSnapshotCache.clear()
}

// 获取远程节点的容器和网络，短时间内复用缓存，失败或取消时返回 null。
async function fetchRemoteSnapshot(
    peer: { id: string; name: string },
    canNetworks: boolean,
    signal: AbortSignal
): Promise<RemoteNodeSnapshot | null> {
    if (signal.aborted) {
        return null
    }
    const now = Date.now()
    const cached = remoteSnapshotCache.get(peer.id)
    if (cached && cached.expiresAt > now) {
        return {
            nodeId: peer.id,
            nodeName: peer.name,
            containers: cached.containers,
            networks: canNetworks ? cached.networks : [],
        }
    }

    const [containersRes, networksRes] = await Promise.allSettled([
        api.nodeContainerList(peer.id, signal),
        canNetworks ? api.nodeNetworkList(peer.id, signal) : Promise.resolve(undefined),
    ])
    if (signal.aborted) {
        return null
    }
    if (containersRes.status !== 'fulfilled') {
        return null
    }
    const containers = containersRes.value?.payload ?? []
    const networks = networksRes.status === 'fulfilled' ? (networksRes.value?.payload ?? []) : []
    // 网络列表失败时允许短暂展示（不可直连），但不写入缓存以免长时间掩盖共享网络
    if (canNetworks && networksRes.status === 'fulfilled') {
        remoteSnapshotCache.set(peer.id, {
            expiresAt: Date.now() + CACHE_TTL_MS,
            containers,
            networks,
        })
    }
    return {
        nodeId: peer.id,
        nodeName: peer.name,
        containers,
        networks,
    }
}

// 以有限并发处理数组，结果顺序与输入一致。
async function mapWithConcurrency<T, R>(
    items: T[],
    limit: number,
    worker: (item: T) => Promise<R>
): Promise<R[]> {
    const results: R[] = new Array(items.length)
    let cursor = 0
    const runners = Array.from({ length: Math.min(limit, items.length) }, async () => {
        while (cursor < items.length) {
            const index = cursor++
            results[index] = await worker(items[index])
        }
    })
    await Promise.all(runners)
    return results
}

interface LoadUpstreamTargetsOptions {
    signal: AbortSignal
    /** 中止后不再回调。 */
    onUpdate: (catalog: UpstreamTargetCatalog) => void
}

// 判断当前用户是否有权读取任一类上游目标。
function canLoadUpstreamTargets() {
    const portal = usePortal()
    return portal.hasPerm('GET /api/docker/containers') ||
        portal.hasPerm('GET /api/swarm/services') ||
        portal.hasPerm('GET /api/node/nodes')
}

// 加载上游目标；先返回本机结果，再随远程节点完成逐步更新。
export async function loadUpstreamTargets(options: LoadUpstreamTargetsOptions): Promise<void> {
    const { signal, onUpdate } = options
    const portal = usePortal()

    const canContainers = portal.hasPerm('GET /api/docker/containers')
    const canNetworks = portal.hasPerm('GET /api/docker/networks')
    const canSwarm = portal.hasPerm('GET /api/swarm/services')
    const canNodes = portal.hasPerm('GET /api/node/nodes')
    const currentNodeId = portal.currentNodeId || ''
    const canLoadRemote = canNodes && canContainers

    const [containersRes, networksRes, swarmRes] = await Promise.allSettled([
        canContainers ? api.dockerContainerList(false, undefined, signal) : undefined,
        canNetworks ? api.dockerNetworkList(signal) : undefined,
        canSwarm ? api.swarmServiceList(signal) : undefined,
    ])
    if (signal.aborted) {
        return
    }

    const localContainers = containersRes.status === 'fulfilled'
        ? (containersRes.value?.payload ?? []).filter(c => c.state === 'running')
        : []
    const localNetworks = networksRes.status === 'fulfilled'
        ? (networksRes.value?.payload ?? [])
        : []
    const swarmServices = swarmRes.status === 'fulfilled'
        ? (swarmRes.value?.payload ?? [])
        : []

    const publish = (nodes: NodeInfo[], remoteSnapshots: RemoteNodeSnapshot[], remoteLoading: boolean) => onUpdate({
        targets: buildUpstreamTargets({
            currentNodeId,
            localContainers,
            localNetworks,
            swarmServices,
            nodes,
            remoteSnapshots,
        }),
        remoteLoading,
    })

    if (canNodes && portal.nodes.length === 0 && !portal.nodesLoadFailed) {
        // 先渲染本机目标，再在后台拉取节点列表和远程容器
        publish([], [], canLoadRemote)
        await portal.nodeLoad(true)
        if (signal.aborted) {
            return
        }
    }

    const nodes = canNodes ? portal.nodes : []
    const peers: Array<{ id: string; name: string }> = []
    if (canLoadRemote) {
        if (currentNodeId !== '') {
            peers.push({ id: '', name: '中控' })
        }
        for (const node of nodes) {
            if (node.online && node.id !== currentNodeId) {
                peers.push({ id: node.id, name: node.name })
            }
        }
    }

    publish(nodes, [], peers.length > 0)
    if (peers.length === 0) {
        return
    }

    const snapshots = await mapWithConcurrency(peers, REMOTE_CONCURRENCY, peer =>
        fetchRemoteSnapshot(peer, canNetworks, signal).catch(() => null)
    )
    if (signal.aborted) {
        return
    }
    publish(nodes, snapshots.filter(s => s !== null), false)
}

// 管理弹窗的可选上游目标。实例须存为组件数据，加载进度才会触发渲染。
export class UpstreamTargetLoader {
    targets: UpstreamTarget[] = []
    gatewayKey = ''
    remoteLoading = false
    private controller: AbortController | null = null

    // 当前账号是否可加载目标
    get available() {
        return canLoadUpstreamTargets()
    }

    // 重新加载目标，远程节点结果会陆续补充。
    load() {
        this.targets = []
        this.gatewayKey = ''
        this.abort()
        if (!this.available) {
            return
        }
        const controller = new AbortController()
        this.controller = controller
        void loadUpstreamTargets({
            signal: controller.signal,
            onUpdate: catalog => {
                this.targets = catalog.targets
                this.remoteLoading = catalog.remoteLoading
            },
        })
    }

    // 取消加载，用于关闭弹窗
    abort() {
        this.controller?.abort()
        this.controller = null
        this.remoteLoading = false
    }
}
