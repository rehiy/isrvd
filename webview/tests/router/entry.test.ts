import { expect, it, vi } from 'vitest'

it.each([
    ['/n#/overview', '/#/overview'],
    ['/panel/abc?lang=zh%2DCN#/docker/containers?tab=running', '/panel/?lang=zh%2DCN#/docker/containers?tab=running'],
    ['/panel/n/abcdefghij/typo#/local/monitor', '/panel/n/abcdefghij/#/local/monitor'],
    ['/n/#/overview', '/n/#/overview'],
    ['/n/abcdefghij/#/overview', '/n/abcdefghij/#/overview']
])('normalizes %s before hash history captures its base', async (entry, expected) => {
    vi.resetModules()
    const original = window.location.href
    const state = window.history.state
    const length = window.history.length
    window.history.replaceState({ position: 0 }, '', entry)
    const { default: router } = await import('@/router')
    try {
        expect(window.location.href).toBe(window.location.origin + expected)
        expect(router.options.history.base).toBe(expected.split('#')[0] + '#')
        expect(window.history.state).toEqual({ position: 0 })
        expect(window.history.length).toBe(length)
    } finally {
        router.options.history.destroy()
        window.history.replaceState(state, '', original)
    }
})
