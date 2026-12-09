import { describe, expect, it, vi } from 'vitest'

vi.mock('vue-router', () => ({
    createRouter: () => ({ beforeEach: vi.fn() }),
    createWebHashHistory: () => ({})
}))

import { canAccessRoute } from '@/router'

const route = (path: string, meta: Record<string, unknown> = {}) => ({ path, meta })
const allow = (...perms: string[]) => (perm: string) => perms.includes(perm)
const check = (to: ReturnType<typeof route>, hasPerm?: (perm: string) => boolean, nodeId = '') =>
    canAccessRoute(to, hasPerm, nodeId)

describe('canAccessRoute', () => {
    it('blocks center-only pages from a node view', () => {
        expect(check(route('/account/members', { centerOnly: true }), allow(), 'node-1')).toBe(false)
        expect(check(route('/account/members', { centerOnly: true }), allow())).toBe(true)
    })

    it('allows everything before permissions are ready', () => {
        expect(check(route('/node/access'))).toBe(true)
        expect(check(route('/docker/containers'), undefined, 'node-1')).toBe(true)
    })

    it('matches meta.permissions with some', () => {
        const to = route('/system/config/metrics', { permissions: ['GET /api/system/config', 'metrics'] })
        expect(check(to, allow('metrics'))).toBe(true)
        expect(check(to, allow('GET /api/system/config'))).toBe(true)
        expect(check(to, allow('other'))).toBe(false)
    })

    it('allows public modules and delegates other modules by name', () => {
        expect(check(route('/overview'), allow())).toBe(true)
        expect(check(route('/account/password'), allow())).toBe(true)
        expect(check(route('/local/process'), allow())).toBe(true)
        expect(check(route('/'), allow())).toBe(true)
        expect(check(route('/docker/containers'), allow('docker'))).toBe(true)
        expect(check(route('/docker/containers'), allow())).toBe(false)
    })
})
