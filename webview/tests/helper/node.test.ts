import { afterEach, describe, expect, it, vi } from 'vitest'

import api from '@/service/api'
import type { NodeInfo, NodePortMap } from '@/service/types'

import { NODE_LIST_PERM, centerUrl, nodeLocation, nodeMissingFeatures, nodePath, nodeStatus, switchNode } from '@/helper/node'
import { portmapIs, portmapPatch } from '@/helper/portmap'

vi.mock('@/service/api', () => ({ default: { nodeList: vi.fn(), nodePortMapUpdate: vi.fn() } }))

afterEach(() => vi.unstubAllGlobals())

const stubLocation = (pathname: string): void => {
    vi.stubGlobal('window', { location: { pathname, origin: 'https://center.example.invalid' } })
}

describe('node helpers', () => {
    it('reports status text and classes', () => {
        expect(nodeStatus({ status: 'pending', online: false })).toEqual({ text: '待接入', cls: 'text-slate-500' })
        expect(nodeStatus({ status: 'revoked', online: true })).toEqual({ text: '已吊销', cls: 'text-slate-500' })
        expect(nodeStatus({ status: 'active', online: false })).toEqual({ text: '离线', cls: 'text-red-500 font-medium' })
        expect(nodeStatus({ status: 'active', online: true })).toEqual({ text: '在线', cls: 'text-emerald-600 font-medium' })
    })

    it('lists missing features only after negotiation', () => {
        expect(nodeMissingFeatures({ negotiated: false })).toEqual([])
        expect(nodeMissingFeatures({ negotiated: true, features: ['portmap'] })).toEqual([])
        expect(nodeMissingFeatures({ negotiated: true, features: [] })).toEqual(['端口转发'])
        expect(NODE_LIST_PERM).toBe('GET /api/node/nodes')
    })
})

describe('port forwarding edits', () => {
    it('submits the original snapshot without mutating it or overwriting a changed rule', async () => {
        const original: NodePortMap = { proto: 'tcp', bind: '127.0.0.1', listen: 20000, target: '127.0.0.1:22' }
        const existing: NodeInfo = {
            id: 'node-1', name: 'demo', status: 'active', hostname: '', os: '', arch: '', createdAt: '',
            portmaps: [original], online: false, latency: 0, negotiated: false
        }
        vi.mocked(api.nodeList).mockResolvedValue({ success: true, payload: [existing] })
        const update = vi.mocked(api.nodePortMapUpdate).mockResolvedValue({ success: true })
        expect(await portmapPatch(existing.id, list => {
            if (list[0]) {
                list[0].target = '127.0.0.1:23'
            }
            return list
        })).toBe(true)
        expect(update).toHaveBeenCalledExactlyOnceWith(existing.id, {
            expected_portmaps: [original], portmaps: [{ ...original, target: '127.0.0.1:23' }]
        })
        expect(original.target).toBe('127.0.0.1:22')
        expect(portmapIs(original, { ...original, target: '127.0.0.1:23' })).toBe(false)
        expect(await portmapPatch(existing.id, () => null)).toBe(false)
        expect(update).toHaveBeenCalledOnce()
    })
})

describe('node location helpers', () => {
    it('extracts node id from page path', () => {
        stubLocation('/isrvd/n/abcdefghij/')
        expect(nodeLocation()).toEqual({ root: '/isrvd/', id: 'abcdefghij' })
        expect(centerUrl()).toBe('https://center.example.invalid/isrvd')
        expect(nodePath('')).toBe('/isrvd/')
        expect(nodePath('other-node')).toBe('/isrvd/n/other-node/')
    })

    it('treats the center index as local root', () => {
        stubLocation('/isrvd/index.html')
        expect(nodeLocation()).toEqual({ root: '/isrvd/', id: '' })
        expect(nodePath('abcdefghij')).toBe('/isrvd/n/abcdefghij/')
    })

    it('switches node by reloading with the hash', () => {
        stubLocation('/isrvd/')
        switchNode('abcdefghij', '#/overview')
        expect(window.location.href).toBe('/isrvd/n/abcdefghij/#/overview')
    })
})
