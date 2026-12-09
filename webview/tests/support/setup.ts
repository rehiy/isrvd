import { afterAll, vi } from 'vitest'

// 组件 smoke 挂载不得发出真实请求；API 服务层统一替换为可兑现的桩。
vi.mock('@/service/api', () => ({
    default: new Proxy({}, { get: () => () => Promise.resolve({}) })
}))

// jsdom 不实现 canvas；xterm 在导入时会探测 getContext。
if (typeof HTMLCanvasElement !== 'undefined') {
    const original = HTMLCanvasElement.prototype.getContext
    HTMLCanvasElement.prototype.getContext = vi.fn(() => null) as never
    afterAll(() => {
        HTMLCanvasElement.prototype.getContext = original
    })
}

// jsdom 不实现 ResizeObserver；布局组件挂载时会注册观察器。
if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
        observe() {
        }
        unobserve() {
        }
        disconnect() {
        }
    } as never
}
