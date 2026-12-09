import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { expect, vi } from 'vitest'
import type { Component } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

type PropDefinition = { type?: unknown; default?: unknown } | unknown
type ComponentEntry = unknown | [unknown, Record<string, unknown>]

const makeRouter = () => createRouter({
    history: createMemoryHistory(),
    routes: [
        { path: '/', component: { render: () => null } },
        { path: '/:pathMatch(.*)*', component: { render: () => null } }
    ]
})

const defaultFor = (type: unknown): unknown => {
    if (Array.isArray(type)) {
        return defaultFor(type[0])
    }
    if (type === String) {
        return ''
    }
    if (type === Number) {
        return 0
    }
    if (type === Boolean) {
        return false
    }
    if (type === Array) {
        return []
    }
    if (type === Object) {
        return {}
    }
    return undefined
}

const stubProp = (definition: PropDefinition): unknown => {
    const isType = typeof definition === 'function' || Array.isArray(definition)
    const type = isType ? definition : (definition as { type?: unknown } | undefined)?.type
    const fallback = (definition as { default?: unknown } | undefined)?.default
    const value = defaultFor(type)
    if (value !== undefined) {
        return value
    }
    if (typeof fallback === 'function' && (type === Array || type === Object)) {
        return fallback()
    }
    return fallback ?? (type === Function ? () => undefined : undefined)
}

const requiredProps = (component: Record<string, unknown>): Record<string, unknown> => {
    const props = component.props
    if (Array.isArray(props)) {
        return Object.fromEntries(props.map(name => [name, '']))
    }
    if (!props || typeof props !== 'object') {
        return {}
    }
    return Object.fromEntries(Object.entries(props as Record<string, PropDefinition>).map(([name, def]) => [name, stubProp(def)]))
}

export const expectVueComponent = (component: unknown, filename?: string, props: Record<string, unknown> = {}): void => {
    expect(component).toBeTypeOf('object')
    const value = component as Record<string, unknown>
    expect(typeof value.setup === 'function' || typeof value.render === 'function').toBe(true)
    const file = String(value.__file ?? '')
    expect(file.endsWith('.vue')).toBe(true)
    if (filename) {
        expect(file.endsWith(filename)).toBe(true)
    }
    const wrapper = mount(component as Component, {
        props: { ...requiredProps(value), ...props },
        global: {
            plugins: [createPinia(), makeRouter()],
            mocks: {
                $t: (key: string) => key,
                $route: { params: { id: 'test-service' }, query: {}, name: '', path: '/', fullPath: '/', meta: {} },
                $router: { push: vi.fn(), replace: vi.fn(), back: vi.fn() }
            },
            stubs: { RouterLink: true, RouterView: true }
        }
    })
    expect(wrapper.exists()).toBe(true)
    wrapper.unmount()
}

export const expectVueComponents = (components: ComponentEntry[]): void => {
    expect(components.length).toBeGreaterThan(0)
    for (const entry of components) {
        if (Array.isArray(entry)) {
            expectVueComponent(entry[0], undefined, entry[1])
        } else {
            expectVueComponent(entry)
        }
    }
}
