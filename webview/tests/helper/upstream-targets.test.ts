import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, reactive } from 'vue'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo, DockerNetworkInfo, NodeInfo, SwarmServiceInfo } from '@/service/types'

import {
    buildUpstreamTargets,
    clearUpstreamTargetCache,
    findSharedOverlays,
    findTargetPortsByHost,
    loadUpstreamTargets,
    parseContainerPorts,
    parseDockerPort,
    parseSwarmServicePorts,
    suggestGatewayContainer,
    UpstreamTargetLoader,
} from '@/helper/upstream-targets'

vi.mock('@/service/api', () => ({
    default: {
        dockerContainerList: vi.fn(),
        dockerNetworkList: vi.fn(),
        swarmServiceList: vi.fn(),
        nodeContainerList: vi.fn(),
        nodeNetworkList: vi.fn(),
    },
}))

const makeContainer = (overrides: Partial<DockerContainerInfo> = {}): DockerContainerInfo => ({
    id: 'c1',
    name: 'web',
    image: 'nginx:latest',
    state: 'running',
    status: 'Up 1h',
    ports: ['80/tcp'],
    networks: ['sdnet'],
    created: 1,
    ...overrides,
})

const buildLocalTargets = (localContainers: DockerContainerInfo[]) => buildUpstreamTargets({
    currentNodeId: '',
    localContainers,
    localNetworks: [],
    swarmServices: [],
    nodes: [],
    remoteSnapshots: [],
})

const makeNetwork = (overrides: Partial<DockerNetworkInfo> = {}): DockerNetworkInfo => ({
    id: 'net-overlay-1',
    name: 'sdnet',
    driver: 'overlay',
    subnet: '10.0.1.0/24',
    scope: 'swarm',
    ...overrides,
})

const makeNode = (overrides: Partial<NodeInfo> = {}): NodeInfo => ({
    id: 'node-b-12345',
    name: '节点 B',
    status: 'active',
    hostname: 'host-b',
    os: 'linux',
    arch: 'amd64',
    createdAt: '',
    online: true,
    latency: 12,
    negotiated: true,
    ...overrides,
})

describe('helper/upstream-targets', () => {
    beforeEach(() => {
        setActivePinia(createPinia())
        clearUpstreamTargetCache()
        vi.clearAllMocks()
    })

    afterEach(() => {
        vi.restoreAllMocks()
    })

    it('parses docker ports across exposed, mapped, IPv4 and IPv6 formats', () => {
        expect(parseDockerPort('80/tcp')).toEqual({ privatePort: '80', proto: 'tcp' })
        expect(parseDockerPort('8080:80/tcp')).toEqual({ publicPort: '8080', privatePort: '80', proto: 'tcp' })
        expect(parseDockerPort('127.0.0.1:8080:80/udp')).toEqual({ bindIP: '127.0.0.1', publicPort: '8080', privatePort: '80', proto: 'udp' })
        expect(parseDockerPort(':::8443:443/tcp')).toEqual({ bindIP: '::', publicPort: '8443', privatePort: '443', proto: 'tcp' })
        expect(parseDockerPort('invalid')).toBeNull()

        expect(parseContainerPorts(['8080:80/tcp', '127.0.0.1:9090:80/tcp', '443/tcp', '53/udp'])).toEqual({
            ports: [
                { port: '53', proto: 'udp' },
                { port: '80', proto: 'tcp' },
                { port: '443', proto: 'tcp' },
            ],
            publishesExternalWebPort: false,
        })
        expect(parseContainerPorts(['127.0.0.1:80:8080/tcp', '192.168.1.10:443:9443/tcp']).publishesExternalWebPort).toBe(true)

        expect(parseSwarmServicePorts([
            { protocol: 'TCP', targetPort: 8080, publishedPort: 80, publishMode: 'ingress' },
            { protocol: 'tcp', targetPort: 8080, publishedPort: 81, publishMode: 'host' },
            { protocol: 'udp', targetPort: 0, publishedPort: 5353, publishMode: 'ingress' },
        ])).toEqual([
            { port: '5353', proto: 'udp' },
            { port: '8080', proto: 'tcp' },
        ])
    })

    describe('gateway suggestion', () => {
        it('matches local container image names or isrvd variant tags in catalog order', () => {
            const unrelated = buildLocalTargets([
                makeContainer({ id: 'name-only', name: 'apisix' }),
                makeContainer({ id: 'registry-only', image: 'apisix.example/team/app:latest' }),
                makeContainer({ id: 'tag-only', image: 'team/app:apisix' }),
                makeContainer({ id: 'partial-word', image: 'team/apisixish:latest' }),
                makeContainer({ id: 'slim', image: 'rehiy/isrvd:latest' }),
            ])
            const [caddy, custom, official] = buildLocalTargets([
                makeContainer({ id: 'caddy', image: 'registry.local:5000/team/isrvd:caddy-v2@sha256:abc' }),
                makeContainer({ id: 'custom', image: 'team/custom-apisix-gateway:v3' }),
                makeContainer({ id: 'official', image: 'apache/apisix:3' }),
            ])
            const targets = [...unrelated, caddy, custom, official]

            expect(suggestGatewayContainer(targets, 'apisix')).toBe(custom)
            expect(suggestGatewayContainer(targets, 'caddy')).toBe(caddy)
            expect(suggestGatewayContainer(unrelated, 'apisix')).toBeUndefined()
            expect(suggestGatewayContainer([{ ...caddy, kind: 'remote_overlay' }], 'caddy')).toBeUndefined()
        })

        it('prefers the first matching image that publishes an external TCP web port', () => {
            const [app, unmapped, https, http] = buildLocalTargets([
                makeContainer({ id: 'app', ports: ['80:8080/tcp'] }),
                makeContainer({ id: 'unmapped', image: 'apache/apisix:3', ports: ['9080/tcp'] }),
                makeContainer({ id: 'https', image: 'rehiy/isrvd:apisix', ports: ['9443/tcp', '192.168.1.10:443:9443/tcp'] }),
                makeContainer({ id: 'http', image: 'apache/apisix:3', ports: ['80:9080/tcp'] }),
            ])

            expect(suggestGatewayContainer([app, unmapped, https, http], 'apisix')).toBe(https)
            expect(suggestGatewayContainer([app, unmapped, http], 'apisix')).toBe(http)
            expect(https.ports).toEqual([{ port: '9443', proto: 'tcp' }])
            expect(https.defaultPort).toBe('9443')
        })

        it.each([
            ['declared ports', ['80/tcp', '443/tcp']],
            ['a nonstandard host port', ['8443:443/tcp']],
            ['UDP', ['443:9443/udp']],
            ['IPv4 loopback', ['127.0.0.1:80:9080/tcp']],
            ['IPv6 loopback', ['::1:443:9443/tcp']],
        ] as const)('keeps catalog order when the only port evidence is %s', (_reason, ports) => {
            const [first, next] = buildLocalTargets([
                makeContainer({ id: 'first', image: 'apache/apisix:3', ports: ['9080/tcp'] }),
                makeContainer({ id: 'next', image: 'apache/apisix:3', ports: [...ports] }),
            ])

            expect(suggestGatewayContainer([first, next], 'apisix')).toBe(first)
        })
    })

    it('matches shared overlay networks strictly by driver and network ID', () => {
        const local = [
            makeNetwork({ id: 'ov-shared', name: 'sdnet', driver: 'overlay' }),
            makeNetwork({ id: 'br-local', name: 'bridge', driver: 'bridge' }),
        ]
        const remote = [
            makeNetwork({ id: 'ov-shared', name: 'sdnet', driver: 'overlay' }),
            makeNetwork({ id: 'ov-other', name: 'sdnet-isolated', driver: 'overlay' }),
            makeNetwork({ id: 'br-local', name: 'bridge', driver: 'bridge' }),
        ]
        const matched = findSharedOverlays(local, remote)
        expect(Array.from(matched.entries())).toEqual([
            ['sdnet', { id: 'ov-shared', localName: 'sdnet', remoteName: 'sdnet' }],
        ])
        expect(findSharedOverlays(
            [makeNetwork({ id: 'id-a', name: 'sdnet' })],
            [makeNetwork({ id: 'id-b', name: 'sdnet' })]
        ).size).toBe(0)
    })

    it('builds targets with shared overlay matching, conflict detection, unreachable grouping, and center portmaps', () => {
        const localNetworks = [makeNetwork({ id: 'ov-1', name: 'sdnet', driver: 'overlay' })]
        const localContainers = [
            makeContainer({ id: 'self', name: 'isrvd-center', isSelf: true, ports: ['8080:8080/tcp'] }),
            makeContainer({ id: 'local-dup', name: 'api', ports: ['3000/tcp'] }),
            makeContainer({ id: 'local-stopped', name: 'old', state: 'exited' }),
        ]
        const swarmServices: SwarmServiceInfo[] = [
            {
                id: 'svc-1',
                name: 'backend',
                image: 'backend:1',
                mode: 'replicated',
                replicas: 2,
                runningTasks: 2,
                networks: ['sdnet'],
                ports: [{ protocol: 'tcp', targetPort: 9000, publishedPort: 0, publishMode: 'ingress' }],
                createdAt: '',
                updatedAt: '',
            },
        ]
        const nodes = [
            makeNode({
                id: 'node-b-12345',
                name: '节点 B',
                portmaps: [
                    { name: 'SSH', proto: 'tcp', bind: '127.0.0.1', listen: 20022, target: '127.0.0.1:22' },
                    { name: 'Web', proto: 'tcp', bind: '0.0.0.0', listen: 20080, target: 'web-b:80' },
                    { name: 'DNS', proto: 'udp', bind: '127.0.0.1', listen: 25353, target: '127.0.0.1:53' },
                ],
            }),
        ]
        const remoteSnapshots = [
            {
                nodeId: 'node-b-12345',
                nodeName: '节点 B',
                networks: [makeNetwork({ id: 'ov-1', name: 'sdnet', driver: 'overlay' })],
                containers: [
                    makeContainer({ id: 'r-dup', name: 'api', ports: ['3001/tcp'], networks: ['sdnet'], labels: { 'com.docker.compose.project': 'demo' } }),
                    makeContainer({ id: 'r-ok', name: 'worker', ports: ['8080:80/tcp'], networks: ['sdnet'] }),
                    makeContainer({ id: 'r-swarm', name: 'backend.1.xyz', isSwarm: true, ports: ['9000/tcp'], networks: ['sdnet'] }),
                    makeContainer({ id: 'r-isolated', name: 'local-only', ports: ['80/tcp'], networks: ['demo_default'] }),
                ],
            },
            {
                nodeId: 'node-c-12345',
                nodeName: '节点 C',
                networks: [makeNetwork({ id: 'ov-other', name: 'sdnet', driver: 'overlay' })],
                containers: [makeContainer({ id: 'c-1', name: 'isolated-c', networks: ['sdnet'] })],
            },
        ]

        const targets = buildUpstreamTargets({
            currentNodeId: '',
            localContainers,
            localNetworks,
            swarmServices,
            nodes,
            remoteSnapshots,
        })

        expect(targets.find(t => t.host === 'old')).toBeUndefined()
        expect(targets.find(t => t.key === 'local:local-dup')?.conflict).toBe(true)
        expect(targets.find(t => t.key === 'remote:node-b-12345:r-dup')?.conflict).toBe(true)
        expect(targets.find(t => t.key === 'remote:node-b-12345:r-ok')).toMatchObject({
            kind: 'remote_overlay',
            selectable: true,
            host: 'worker',
            defaultPort: '80',
            conflict: false,
        })

        const remoteBOrder = targets.filter(t => t.kind === 'remote_overlay' && t.nodeId === 'node-b-12345').map(t => t.title)
        expect(remoteBOrder).toEqual(['api', 'worker', 'backend.1.xyz'])

        expect(targets.find(t => t.key === 'unreachable:node-b-12345:r-isolated')).toMatchObject({
            selectable: false,
            disabledReason: '未加入共享网络',
        })
        expect(targets.find(t => t.key === 'unreachable:node-c-12345:c-1')).toMatchObject({
            selectable: false,
            disabledReason: '未与当前节点共享 overlay 网络',
        })

        expect(targets.find(t => t.key === 'swarm:svc-1')).toMatchObject({
            kind: 'swarm_service',
            host: 'backend',
            defaultPort: '9000',
        })

        const portmaps = targets.filter(t => t.kind === 'portmap')
        expect(portmaps).toHaveLength(2)
        expect(portmaps[0]).toMatchObject({ host: '127.0.0.1', defaultPort: '20022' })
        expect(portmaps[1]).toMatchObject({ host: 'isrvd-center', defaultPort: '20080' })

        // 节点视角不包含中控 portmap
        const agentTargets = buildUpstreamTargets({
            currentNodeId: 'node-b-12345',
            localContainers,
            localNetworks,
            swarmServices: [],
            nodes,
            remoteSnapshots: [],
        })
        expect(agentTargets.some(t => t.kind === 'portmap')).toBe(false)

        expect(findTargetPortsByHost(targets, 'worker')).toEqual([{ port: '80', proto: 'tcp' }])
    })

    it('loads local targets progressively and isolates failing remote nodes', async () => {
        const portal = usePortal()
        const perms = new Set(['GET /api/docker/containers', 'GET /api/docker/networks', 'GET /api/node/nodes'])
        vi.spyOn(portal, 'hasPerm').mockImplementation(perm => perms.has(perm))
        portal.nodes = [
            makeNode({ id: 'node-b-12345', name: '节点 B', online: true }),
            makeNode({ id: 'node-c-12345', name: '节点 C', online: true }),
            makeNode({ id: 'node-off-123', name: '离线节点', online: false }),
        ]

        vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: [makeContainer({ id: 'l1', name: 'local-app' })] })
        vi.mocked(api.dockerNetworkList).mockResolvedValue({ success: true, payload: [makeNetwork({ id: 'ov-1', name: 'sdnet' })] })
        vi.mocked(api.nodeContainerList)
            .mockResolvedValueOnce({ success: true, payload: [makeContainer({ id: 'b1', name: 'compose-b', ports: ['3000/tcp'] })] })
            .mockRejectedValueOnce(new Error('timeout'))
        vi.mocked(api.nodeNetworkList)
            .mockResolvedValueOnce({ success: true, payload: [makeNetwork({ id: 'ov-1', name: 'sdnet' })] })
            .mockResolvedValueOnce({ success: true, payload: [] })

        const updates: Array<{ remoteLoading: boolean; hosts: string[] }> = []
        const controller = new AbortController()
        await loadUpstreamTargets({
            signal: controller.signal,
            onUpdate: catalog => {
                updates.push({
                    remoteLoading: catalog.remoteLoading,
                    hosts: catalog.targets.filter(t => t.selectable).map(t => t.host),
                })
            },
        })

        expect(updates).toEqual([
            { remoteLoading: true, hosts: ['local-app'] },
            { remoteLoading: false, hosts: ['local-app', 'compose-b'] },
        ])
        expect(api.swarmServiceList).not.toHaveBeenCalled()
        expect(api.nodeContainerList).toHaveBeenCalledTimes(2)
    })

    it('stops emitting updates when aborted before remote responses finish', async () => {
        const portal = usePortal()
        vi.spyOn(portal, 'hasPerm').mockReturnValue(true)
        portal.nodes = [makeNode({ id: 'node-b-12345', name: '节点 B', online: true })]

        vi.mocked(api.dockerContainerList).mockResolvedValue({ success: true, payload: [] })
        vi.mocked(api.dockerNetworkList).mockResolvedValue({ success: true, payload: [] })
        vi.mocked(api.swarmServiceList).mockResolvedValue({ success: true, payload: [] })
        let resolveRemote!: (value: Awaited<ReturnType<typeof api.nodeContainerList>>) => void
        vi.mocked(api.nodeContainerList).mockReturnValue(new Promise(resolve => { resolveRemote = resolve }))
        vi.mocked(api.nodeNetworkList).mockResolvedValue({ success: true, payload: [] })

        const onUpdate = vi.fn()
        const controller = new AbortController()
        const promise = loadUpstreamTargets({ signal: controller.signal, onUpdate })
        await Promise.resolve()
        await Promise.resolve()
        controller.abort()
        resolveRemote({ success: true, payload: [makeContainer({ id: 'b1', name: 'late' })] })
        await promise

        expect(onUpdate.mock.calls.some(([catalog]) => catalog.targets.some((t: { host: string }) => t.host === 'late'))).toBe(false)
    })

    it('resets loader state on reload and drops results of the aborted load', async () => {
        const portal = usePortal()
        vi.spyOn(portal, 'hasPerm').mockImplementation(perm => perm === 'GET /api/docker/containers')
        let resolveFirst!: (value: Awaited<ReturnType<typeof api.dockerContainerList>>) => void
        vi.mocked(api.dockerContainerList)
            .mockReturnValueOnce(new Promise(resolve => { resolveFirst = resolve }))
            .mockResolvedValueOnce({ success: true, payload: [makeContainer({ id: 'l2', name: 'second' })] })

        const loader = reactive(new UpstreamTargetLoader())
        const hosts = computed(() => loader.targets.map(target => target.host))
        expect(hosts.value).toEqual([])
        loader.load()
        loader.gatewayKey = 'local:old'
        loader.load()
        expect(loader.gatewayKey).toBe('')
        await vi.waitFor(() => expect(hosts.value).toEqual(['second']))

        resolveFirst({ success: true, payload: [makeContainer({ id: 'l1', name: 'first' })] })
        await new Promise(resolve => setTimeout(resolve))
        expect(hosts.value).toEqual(['second'])
    })
})
