import { afterAll, describe, expect, it } from 'vitest'

import router, { canAccessRoute } from '@/router'

afterAll(() => router.options.history.destroy())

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

    it.each([
        ['/docker/container/container-1/logs', 'GET /api/docker/container/:id/logs', 'docker'],
        ['/swarm/service/service-1/logs', 'GET /api/swarm/service/:id/logs', 'swarm']
    ])('requires the shared log permission for %s', (path, logsPerm, modulePerm) => {
        const to = router.resolve(path)
        expect(to.meta.permissions).toEqual([logsPerm])
        expect(check(to, allow(logsPerm))).toBe(true)
        expect(check(to, allow(modulePerm))).toBe(false)
        expect(check(to, allow())).toBe(false)
    })

    it.each([
        ['remote-hosts', '/remote/hosts', {}],
        ['remote-credentials', '/remote/credentials', {}],
        ['remote-ssh', '/remote/ssh/host-1', { id: 'host-1' }],
        ['remote-rdp', '/remote/rdp/host-1', { id: 'host-1' }],
        ['remote-vnc', '/remote/vnc/host-1', { id: 'host-1' }]
    ])('resolves %s within the remote module', (name, path, params) => {
        expect(router.resolve({ name, params }).path).toBe(path)
        expect(router.resolve(path).name).toBe(name)
    })

    it.each([
        ['/remote/rdp/host-1', 'GET /api/remote/rdp/:id'],
        ['/remote/vnc/host-1', 'GET /api/remote/vnc/:id'],
        ['/remote/ssh/host-1', 'GET /api/remote/ssh/:id']
    ])('requires the session permission for %s', (path, permission) => {
        expect(check(router.resolve(path), allow(permission))).toBe(true)
        expect(check(router.resolve(path), allow('GET /api/remote/host/:id'))).toBe(false)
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
