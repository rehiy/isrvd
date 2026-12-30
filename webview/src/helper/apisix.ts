import type {
    ApisixRoute,
    ApisixRouteUpstreamFormNode,
    ApisixRouteUpstreamMode,
    ApisixUpstream,
    ApisixUpstreamConfig,
    ApisixUpstreamScheme,
    ApisixUpstreamPassHost,
    ApisixUpstreamType,
    ApisixUpstreamNode
} from '@/service/types'

import { useLocaleStore } from '@/stores'

import { parseHostPort } from '@/helper/format'

const parseNodeKey = (key: string): ApisixUpstreamNode => {
    if (!key) {
        return { host: '', port: '' }
    }
    const { host, port } = parseHostPort(key)
    return {
        host,
        port: port && /^\d+$/.test(port) ? Number(port) : port
    }
}

const DEFAULT_UPSTREAM_TYPE: ApisixUpstreamType = 'roundrobin'

export const normalizeUpstreamType = (type?: string): ApisixUpstreamType => {
    if (type === 'chash' || type === 'ewma' || type === 'least_conn') {
        return type
    }
    return DEFAULT_UPSTREAM_TYPE
}

const DEFAULT_UPSTREAM_SCHEME: ApisixUpstreamScheme = 'http'

export const normalizeUpstreamScheme = (scheme?: string): ApisixUpstreamScheme => {
    if (scheme === 'https' || scheme === 'grpc' || scheme === 'grpcs') {
        return scheme
    }
    return DEFAULT_UPSTREAM_SCHEME
}

export const UPSTREAM_SCHEME_OPTIONS: Array<{ value: ApisixUpstreamScheme; label: string; desc?: string }> = [
    { value: 'http', label: 'HTTP', desc: '明文回源（默认）' },
    { value: 'https', label: 'HTTPS', desc: '加密回源（TLS）' },
    { value: 'grpc', label: 'gRPC' },
    { value: 'grpcs', label: 'gRPC', desc: '加密回源（TLS）' },
]

export const upstreamHostError = (passHost: ApisixUpstreamPassHost, host: string): string =>
    passHost === 'rewrite' && !host.trim() ? useLocaleStore().t('请填写指定的上游 Host') : ''

export type UpstreamTimeoutForm = {
    timeout_connect: string | number
    timeout_send: string | number
    timeout_read: string | number
}

/** 留空或 0 视为未声明自定义超时。 */
export const hasUpstreamTimeout = (form: UpstreamTimeoutForm): boolean =>
    [form.timeout_connect, form.timeout_send, form.timeout_read].some(value => Number(value) > 0)

export const upstreamAdvancedSummary = (scheme: string, passHost: ApisixUpstreamPassHost, host: string, hasTimeout: boolean): string[] => {
    const t = useLocaleStore().t
    const items: string[] = []
    if (scheme === 'https') {
        items.push(t('HTTPS 回源'))
    } else if (scheme === 'grpc' || scheme === 'grpcs') {
        items.push(scheme === 'grpc' ? 'gRPC' : 'gRPC (TLS)')
    }
    if (passHost === 'node') {
        items.push(t('使用节点 Host'))
    }
    if (passHost === 'rewrite') {
        items.push(t('指定 Host：{0}', host.trim() || t('未填写')))
    }
    if (hasTimeout) {
        items.push(t('自定义超时'))
    }
    return items
}

export const normalizeUpstreamNodes = (upstream?: ApisixUpstreamConfig): ApisixUpstreamNode[] => {
    const nodes = upstream?.nodes
    if (!nodes) {
        return []
    }

    if (Array.isArray(nodes)) {
        return nodes
            .map(node => ({
                host: node?.host || '',
                port: node?.port || '',
                weight: typeof node?.weight === 'number' && node.weight >= 0 ? node.weight : 1
            }))
            .filter(node => node.host || node.port)
    }

    if (typeof nodes === 'object') {
        return Object.entries(nodes).map(([key, weight]) => {
            const parsed = parseNodeKey(key)
            return {
                ...parsed,
                weight: typeof weight === 'number' && weight >= 0 ? weight : 1
            }
        })
    }

    return []
}

export const normalizeUpstreamFormNodes = (upstream?: ApisixUpstreamConfig): ApisixRouteUpstreamFormNode[] => {
    const nodes = normalizeUpstreamNodes(upstream).map(node => ({
        host: String(node.host || ''),
        port: String(node.port || ''),
        weight: typeof node.weight === 'number' && node.weight >= 0 ? node.weight : 1
    }))

    return nodes.length > 0 ? nodes : [{ host: '', port: '', weight: 1 }]
}

export const detectRouteUpstreamMode = (route?: Pick<ApisixRoute, 'upstream_id' | 'upstream'>): ApisixRouteUpstreamMode => {
    if (route?.upstream_id) {
        return 'upstream_id'
    }
    return route?.upstream ? 'nodes' : 'none'
}

/** 引用上游的显示文案：优先上游名称，其次描述，均缺失时回落 ID */
const formatRouteUpstreamRef = (upstreamId: string, upstream?: Pick<ApisixUpstream, 'name' | 'desc'>): string => {
    const t = useLocaleStore().t
    const label = upstream?.name?.trim() || upstream?.desc?.trim()
    return label ? t('引用上游 {0}', label) : t('引用上游 #{0}', upstreamId)
}

const formatRouteUpstream = (
    route: Pick<ApisixRoute, 'upstream_id' | 'upstream'>,
    upstream: Pick<ApisixUpstream, 'name' | 'desc'> | undefined,
    includeType: boolean
): string => {
    const t = useLocaleStore().t
    if (route.upstream_id) {
        return formatRouteUpstreamRef(route.upstream_id, upstream)
    }
    const nodes = normalizeUpstreamNodes(route.upstream)
    if (nodes.length === 0) {
        const service = route.upstream?.service_name
        return typeof service === 'string' && service ? service : t(route.upstream ? '无节点' : '未配置')
    }
    const first = nodes[0]
    const firstLabel = `${first.host || '-'}:${first.port || '-'}`
    if (!includeType) {
        return nodes.length === 1 ? firstLabel : t('{0} 等 {1} 个节点', firstLabel, nodes.length)
    }
    const upstreamType = normalizeUpstreamType(route.upstream?.type)
    return nodes.length === 1
        ? `${upstreamType} · ${firstLabel}`
        : t('{0} · {1} 等 {2} 个节点', upstreamType, firstLabel, nodes.length)
}

export const formatRouteUpstreamSummary = (route: Pick<ApisixRoute, 'upstream_id' | 'upstream'>, upstream?: Pick<ApisixUpstream, 'name' | 'desc'>): string =>
    formatRouteUpstream(route, upstream, true)

/** 仅返回节点信息，引用上游时返回完整摘要 */
export const formatRouteUpstreamNodes = (route: Pick<ApisixRoute, 'upstream_id' | 'upstream'>, upstream?: Pick<ApisixUpstream, 'name' | 'desc'>): string =>
    formatRouteUpstream(route, upstream, false)

interface RouteFormData {
    name: string
    desc: string
    status: number
    priority?: number
    enable_websocket: boolean
    plugin_config_id?: string
    plugins?: Record<string, unknown>
    uris: string
    hosts: string
    upstream_mode: ApisixRouteUpstreamMode
    upstream_id?: string
    upstream_nodes: ApisixRouteUpstreamFormNode[]
    upstream_scheme?: ApisixUpstreamScheme
    upstream_pass_host: ApisixUpstreamPassHost
    upstream_host: string
    timeout_connect?: string | number
    timeout_send?: string | number
    timeout_read?: string | number
}

const buildInlineUpstream = (
    nodes: ApisixRouteUpstreamFormNode[],
    baseUpstream?: ApisixUpstreamConfig | null,
    timeout?: { connect?: string | number; send?: string | number; read?: string | number },
    scheme?: ApisixUpstreamScheme,
    passHost: ApisixUpstreamPassHost = 'pass',
    upstreamHost = ''
): ApisixUpstreamConfig | undefined => {
    const node = nodes[0]
    if (!node) {
        return undefined
    }

    const host = node.host.trim()
    const port = String(node.port).trim()
    if (!host || !port) {
        return undefined
    }

    const connect = Number(timeout?.connect) || 0
    const send = Number(timeout?.send) || 0
    const read = Number(timeout?.read) || 0
    const result: ApisixUpstreamConfig = {
        ...(baseUpstream || {}),
        type: DEFAULT_UPSTREAM_TYPE,
        scheme: scheme || DEFAULT_UPSTREAM_SCHEME,
        pass_host: passHost,
        nodes: [{ host, port: Number(port), weight: 1 }]
    }

    if (passHost === 'rewrite') {
        result.upstream_host = upstreamHost.trim()
    } else {
        delete result.upstream_host
    }

    if (connect > 0 || send > 0 || read > 0) {
        result.timeout = { connect: connect || undefined, send: send || undefined, read: read || undefined }
    } else {
        delete result.timeout
    }

    return result
}

export const isComplexInlineUpstream = (upstream: ApisixUpstreamConfig): boolean => {
    if ((upstream.type && upstream.type !== DEFAULT_UPSTREAM_TYPE) ||
        (upstream.scheme && upstream.scheme !== 'http' && upstream.scheme !== 'https') ||
        (upstream.pass_host && !['pass', 'node', 'rewrite'].includes(upstream.pass_host)) ||
        upstream.discovery_type || upstream.service_name ||
        (upstream.timeout && Object.keys(upstream.timeout).some(key => !['connect', 'send', 'read'].includes(key)))) {
        return true
    }

    const { nodes } = upstream
    if (Array.isArray(nodes)) {
        const [node] = nodes
        return nodes.length !== 1 || !node || typeof node.host !== 'string' || !node.host.trim() ||
            !/^\d+$/.test(String(node.port ?? '')) || (node.weight !== undefined && node.weight !== 1) ||
            Object.keys(node).some(key => !['host', 'port', 'weight'].includes(key))
    }
    const entries = Object.entries(nodes ?? {})
    if (entries.length !== 1) {
        return true
    }
    const [[key, weight]] = entries
    const { host, port } = parseHostPort(key)
    return weight !== 1 || !host.trim() || !/^\d+$/.test(port)
}

export const routeUpstreamSignature = (form: RouteFormData): string => JSON.stringify([
    form.upstream_nodes, form.upstream_scheme,
    form.upstream_pass_host, form.upstream_host, form.timeout_connect, form.timeout_send, form.timeout_read
])

export const preserveRouteUpstream = (form: RouteFormData, original?: ApisixUpstreamConfig | null, initial?: string) =>
    form.upstream_mode === 'nodes' && !!original &&
    (isComplexInlineUpstream(original) || routeUpstreamSignature(form) === initial)

export const buildRoutePayload = (
    formData: RouteFormData,
    baseUpstream?: ApisixUpstreamConfig | null,
    initialUpstream?: string
): ApisixRoute => {
    const payload: ApisixRoute = {
        name: formData.name.trim(),
        desc: formData.desc.trim(),
        status: formData.status,
        priority: formData.priority ?? 0,
        enable_websocket: formData.enable_websocket,
        plugin_config_id: formData.plugin_config_id || '',
        plugins: formData.plugins || {}
    }
    const urisArr = formData.uris.split('\n').map((s: string) => s.trim()).filter(Boolean)
    if (urisArr.length > 1) {
        payload.uris = urisArr
    } else if (urisArr.length === 1) {
        payload.uri = urisArr[0]
    }
    const hostsArr = formData.hosts.split('\n').map((s: string) => s.trim()).filter(Boolean)
    if (hostsArr.length > 1) {
        payload.hosts = hostsArr
    } else if (hostsArr.length === 1) {
        payload.host = hostsArr[0]
    }

    if (formData.upstream_mode === 'upstream_id' && formData.upstream_id?.trim()) {
        payload.upstream_id = formData.upstream_id.trim()
    }

    if (formData.upstream_mode === 'nodes') {
        if (baseUpstream && preserveRouteUpstream(formData, baseUpstream, initialUpstream)) {
            payload.upstream = baseUpstream
            return payload
        }
        const inlineUpstream = buildInlineUpstream(formData.upstream_nodes, baseUpstream, {
            connect: formData.timeout_connect,
            send: formData.timeout_send,
            read: formData.timeout_read
        }, formData.upstream_scheme, formData.upstream_pass_host, formData.upstream_host)
        if (inlineUpstream) {
            payload.upstream = inlineUpstream
        }
    }

    return payload
}
