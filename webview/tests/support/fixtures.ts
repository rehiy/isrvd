// 共享挂载夹具：适配器的未知方法返回 noop，避免 smoke 挂载触发真实 I/O。
export const stubAdapter = new Proxy({ can: {} } as Record<string, unknown>, {
    get: (target, key: string) => key in target ? target[key] : () => undefined
})

export const trendCardProps = {
    name: 'cpu', rank: 0, range: 3600, end: 0, points: []
}
