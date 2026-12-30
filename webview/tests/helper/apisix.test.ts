import { describe, expect, it, vi } from 'vitest'

vi.mock('@/stores', () => ({ useLocaleStore: () => ({ t: (text: string) => text }) }))

import {
    buildRoutePayload, detectRouteUpstreamMode, formatRouteUpstreamNodes, formatRouteUpstreamSummary, isComplexInlineUpstream,
    normalizeUpstreamFormNodes, normalizeUpstreamNodes, normalizeUpstreamScheme, normalizeUpstreamType, routeUpstreamSignature
} from '@/helper/apisix'

describe('normalize upstream helpers', () => {
    it('defaults type and scheme', () => {
        expect(normalizeUpstreamType()).toBe('roundrobin')
        expect(normalizeUpstreamType('chash')).toBe('chash')
        expect(normalizeUpstreamType('ewma')).toBe('ewma')
        expect(normalizeUpstreamType('least_conn')).toBe('least_conn')
        expect(normalizeUpstreamType('unknown')).toBe('roundrobin')
        expect(normalizeUpstreamScheme('https')).toBe('https')
        expect(normalizeUpstreamScheme('grpc')).toBe('grpc')
        expect(normalizeUpstreamScheme('grpcs')).toBe('grpcs')
        expect(normalizeUpstreamScheme()).toBe('http')
    })

    it('normalizes array nodes with weight defaults', () => {
        expect(normalizeUpstreamNodes({ nodes: [{ host: 'a', port: 80 }, { host: '', port: '' }, { host: 'b', port: '', weight: -1 }] }))
            .toEqual([{ host: 'a', port: 80, weight: 1 }, { host: 'b', port: '', weight: 1 }])
    })

    it('parses object node keys including IPv6 literals', () => {
        expect(normalizeUpstreamNodes({ nodes: { 'example.com:80': 2, '[::1]:443': 1 } }))
            .toEqual([{ host: 'example.com', port: 80, weight: 2 }, { host: '::1', port: 443, weight: 1 }])
    })

    it('returns an empty list or a single empty form row', () => {
        expect(normalizeUpstreamNodes()).toEqual([])
        expect(normalizeUpstreamFormNodes()).toEqual([{ host: '', port: '', weight: 1 }])
    })

    it('detects route upstream mode', () => {
        expect(detectRouteUpstreamMode({ upstream_id: 'u1', upstream: { discovery_type: 'dns' } })).toBe('upstream_id')
        expect(detectRouteUpstreamMode({ upstream: { nodes: [{ host: 'a', port: 80 }] } })).toBe('nodes')
        expect(detectRouteUpstreamMode({ upstream: { discovery_type: 'dns', service_name: 'backend' } })).toBe('nodes')
        expect(detectRouteUpstreamMode()).toBe('none')
    })

    it('checks original node data rather than normalized form rows', () => {
        expect(isComplexInlineUpstream({ nodes: { '[::1]:443': 1 }, scheme: 'https' })).toBe(false)
        expect(isComplexInlineUpstream({ nodes: [{ host: 'a', port: 80 }] })).toBe(false)
        expect(isComplexInlineUpstream({ nodes: { a: 1 } })).toBe(true)
        expect(isComplexInlineUpstream({ nodes: { 'a:80': -1 } })).toBe(true)
        expect(isComplexInlineUpstream({ nodes: [{ host: '', port: '' }, { host: 'a', port: 80 }] })).toBe(true)
        const node = { host: 'a', port: 80, priority: 2 }
        expect(isComplexInlineUpstream({ nodes: [node] })).toBe(true)
        expect(isComplexInlineUpstream({ nodes: { 'a:80': 1 }, scheme: 'grpc' })).toBe(true)
    })
})

describe('route upstream summaries', () => {
    it('uses labels for referenced upstreams', () => {
        expect(formatRouteUpstreamSummary({ upstream_id: 'u1' }, { name: 'main' })).toBe('引用上游 {0}')
        expect(formatRouteUpstreamNodes({ upstream_id: 'u1' })).toBe('引用上游 #{0}')
    })

    it('summarizes inline nodes', () => {
        const route = { upstream: { nodes: { 'a:80': 1 } } }
        expect(formatRouteUpstreamSummary(route)).toBe('roundrobin · a:80')
        expect(formatRouteUpstreamNodes(route)).toBe('a:80')
        expect(formatRouteUpstreamSummary({})).toBe('未配置')
        expect(formatRouteUpstreamNodes({})).toBe('未配置')
        const discovery = { upstream: { discovery_type: 'dns', service_name: 'backend' } }
        expect(formatRouteUpstreamSummary(discovery)).toBe('backend')
        expect(formatRouteUpstreamNodes(discovery)).toBe('backend')
        expect(formatRouteUpstreamSummary({ upstream: {} })).toBe('无节点')
        expect(formatRouteUpstreamNodes({ upstream: {} })).toBe('无节点')
        const multiple = { upstream: { nodes: { 'a:80': 1, 'b:80': 1 } } }
        expect(formatRouteUpstreamSummary(multiple)).toBe('{0} · {1} 等 {2} 个节点')
        expect(formatRouteUpstreamNodes(multiple)).toBe('{0} 等 {1} 个节点')
    })
})

const form = (overrides: Record<string, unknown> = {}) => ({
    name: ' route ', desc: ' desc ', status: 1, enable_websocket: false,
    uris: '/a', hosts: '', upstream_mode: 'none', upstream_pass_host: 'pass',
    upstream_host: '', upstream_nodes: [], ...overrides
}) as Parameters<typeof buildRoutePayload>[0]

describe('buildRoutePayload', () => {
    it('trims fields and handles single or multi-line inputs', () => {
        const got = buildRoutePayload(form({ uris: '/a\n /b ', hosts: 'host-a\nhost-b' }))
        expect(got.name).toBe('route')
        expect(got.desc).toBe('desc')
        expect(got.uri).toBeUndefined()
        expect(got.uris).toEqual(['/a', '/b'])
        expect(got.hosts).toEqual(['host-a', 'host-b'])
        expect(got.priority).toBe(0)
    })

    it('references an upstream when requested', () => {
        expect(buildRoutePayload(form({ upstream_mode: 'upstream_id', upstream_id: ' u1 ' })).upstream_id).toBe('u1')
    })

    it('builds inline upstream with timeout, rewrite host and base fields', () => {
        const got = buildRoutePayload(form({
            upstream_mode: 'nodes',
            upstream_nodes: [{ host: ' a ', port: '80', weight: 1 }],
            upstream_scheme: 'https', upstream_pass_host: 'rewrite', upstream_host: ' example.com ',
            timeout_connect: '5', timeout_read: 10
        }), { retries: 2, nodes: { 'old:80': 1 } })
        expect(got.upstream).toEqual({
            type: 'roundrobin', scheme: 'https', pass_host: 'rewrite',
            retries: 2, upstream_host: 'example.com',
            nodes: [{ host: 'a', port: 80, weight: 1 }],
            timeout: { connect: 5, send: undefined, read: 10 }
        })
    })

    it('preserves an unchanged upstream and protects weighted or multiple nodes', () => {
        const initial = form({ upstream_mode: 'nodes', upstream_nodes: [{ host: 'one', port: '80', weight: 1 }] })
        const signature = routeUpstreamSignature(initial)
        const simple = { nodes: { 'one:80': 1 } }
        const complex = { type: 'chash', key: 'host', nodes: { 'one:80': 3, 'two:80': 1 } }
        expect(buildRoutePayload({ ...initial, name: 'new name', upstream_id: 'unused' }, simple, signature).upstream).toBe(simple)
        expect(buildRoutePayload(initial, complex, signature).upstream).toBe(complex)
        const edited = { ...initial, upstream_nodes: [{ host: 'three', port: '81', weight: 1 }] }
        expect(buildRoutePayload(edited, complex, signature).upstream).toBe(complex)
        expect(buildRoutePayload(edited, simple, signature).upstream?.nodes).toEqual([{ host: 'three', port: 81, weight: 1 }])
    })

    it('preserves a discovery upstream until the user references another upstream or removes it', () => {
        const initial = form({ upstream_mode: 'nodes' })
        const signature = routeUpstreamSignature(initial)
        const discovered = { discovery_type: 'dns', service_name: 'backend', discovery_args: { namespace: 'example' } }
        expect(buildRoutePayload({ ...initial, desc: 'new desc' }, discovered, signature).upstream).toBe(discovered)
        const referenced = buildRoutePayload({ ...initial, upstream_mode: 'upstream_id', upstream_id: ' u1 ' }, discovered, signature)
        expect(referenced.upstream_id).toBe('u1')
        expect(referenced).not.toHaveProperty('upstream')
        const removed = buildRoutePayload({ ...initial, upstream_mode: 'none' }, discovered, signature)
        expect(removed).not.toHaveProperty('upstream')
        expect(removed).not.toHaveProperty('upstream_id')
    })

    it('skips incomplete inline nodes and cleans timeout/upstream_host', () => {
        const got = buildRoutePayload(form({ upstream_mode: 'nodes', upstream_nodes: [{ host: '', port: '80' }] }))
        expect(got.upstream).toBeUndefined()
        const clean = buildRoutePayload(form({
            upstream_mode: 'nodes', upstream_nodes: [{ host: 'a', port: '80' }], upstream_pass_host: 'pass'
        }), { nodes: { 'a:80': 1 }, upstream_host: 'stale', timeout: { connect: 1 } })
        expect(clean.upstream?.upstream_host).toBeUndefined()
        expect(clean.upstream?.timeout).toBeUndefined()
    })
})
