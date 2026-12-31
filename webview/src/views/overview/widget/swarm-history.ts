import type { SwarmResourcePoint, SwarmResourcesResult, SwarmTask } from '@/service/types'

type ServicePoint = Required<SwarmResourcePoint>

export interface SwarmServiceTrend {
    id: string
    name: string
    running: number
    latest: ServicePoint
    history: Map<number, ServicePoint>
    liveHistory: Map<number, ServicePoint>
}

// 没有样本时的数据点
const emptyPoint = (ts = 0): ServicePoint => ({ ts, cpuCores: 0, memoryBytes: 0, cpuSamples: 0, memorySamples: 0, cpuTasks: [], memoryTasks: [] })

// 按 Docker 节点去重监控来源。
export function uniqueSwarmSources<T extends SwarmResourcesResult>(sources: T[]) {
    // 一个 Docker 引擎可由中控与多个 Agent 访问，优先保留有更多有效采样的来源。
    const coverage = (source: T) => source.services.reduce((sum, { latest }) => sum + latest.cpuSamples + latest.memorySamples, 0)
    const byNode = new Map<string, T>()
    for (const source of [...sources].sort((a, b) => coverage(b) - coverage(a))) {
        if (source.nodeID && !byNode.has(source.nodeID)) {
            byNode.set(source.nodeID, source)
        }
    }
    return byNode
}

// 将各节点的采样合并为服务趋势，只累加不重复的任务样本。
export function mergeSwarmHistory(
    tasks: SwarmTask[], live: Iterable<SwarmResourcesResult>, history: Iterable<SwarmResourcesResult>, previous: SwarmServiceTrend[], range: number,
    clusterNodes: Set<string>,
) {
    const services = new Map<string, SwarmServiceTrend>()
    const expectedByNode = new Map<string, Map<string, Set<string>>>()
    const running = new Map(tasks.filter(task => task.state === 'running' && task.nodeID && task.serviceID).map(task => [task.id, task]))
    for (const { id, serviceID, serviceName, nodeID } of running.values()) {
        const service = services.get(serviceID) ?? {
            id: serviceID, name: serviceName || serviceID, running: 0, latest: emptyPoint(), history: new Map(), liveHistory: new Map(),
        }
        service.running++
        services.set(serviceID, service)
        const expected = expectedByNode.get(nodeID) ?? new Map<string, Set<string>>()
        const replicas = expected.get(serviceID) ?? new Set<string>()
        replicas.add(id)
        expected.set(serviceID, replicas)
        expectedByNode.set(nodeID, expected)
    }

    for (const source of live) {
        const expected = expectedByNode.get(source.nodeID)
        for (const data of source.services) {
            const service = services.get(data.id)
            const replicas = expected?.get(data.id)
            if (service && replicas) {
                addPoint(service.latest, data.latest, replicas)
            }
        }
    }
    // 通过 Manager 核对节点和服务，历史允许同服务已迁移或更新的旧任务。
    for (const source of history) {
        if (!clusterNodes.has(source.nodeID)) {
            continue
        }
        for (const data of source.services) {
            const service = services.get(data.id)
            if (!service) {
                continue
            }
            for (const sample of data.history) {
                const total = service.history.get(sample.ts) ?? emptyPoint(sample.ts)
                addPoint(total, sample)
                service.history.set(sample.ts, total)
            }
        }
    }

    const end = [...services.values()].reduce((latest, service) => Math.max(latest, service.latest.ts), 0)
    const previousByID = new Map(previous.map(service => [service.id, service.liveHistory]))
    for (const service of services.values()) {
        const samples = new Map(previousByID.get(service.id))
        if (service.latest.cpuSamples || service.latest.memorySamples) {
            samples.set(service.latest.ts, service.latest)
        }
        service.liveHistory = new Map([...samples].filter(([ts]) => ts >= end - range))
    }
    return [...services.values()]
}

interface SwarmTrendPoint {
    ts: number
    cpu?: number | null
    memory?: number | null
}

// 将服务采样转为趋势点，任务构成变化处插入断点。
export function swarmTrendPoints(service: SwarmServiceTrend) {
    const samples = [...new Map([...service.liveHistory, ...service.history]).values()].sort((a, b) => a.ts - b.ts)
    const points: SwarmTrendPoint[] = []
    for (const [index, sample] of samples.entries()) {
        const previous = samples[index - 1]
        if (previous) {
            const gap: SwarmTrendPoint = { ts: (previous.ts + sample.ts) / 2 }
            if (previous.cpuSamples && sample.cpuSamples && !sameTasks(previous.cpuTasks, sample.cpuTasks)) {
                gap.cpu = null
            }
            if (previous.memorySamples && sample.memorySamples && !sameTasks(previous.memoryTasks, sample.memoryTasks)) {
                gap.memory = null
            }
            if (gap.cpu === null || gap.memory === null) {
                points.push(gap)
            }
        }
        points.push({
            ts: sample.ts,
            cpu: sample.cpuSamples ? sample.cpuCores : null,
            memory: sample.memorySamples ? sample.memoryBytes : null,
        })
    }
    return points
}

// ─── 辅助函数 ───

// 将节点采样累加到服务，任务重复或不符合预期时忽略该样本。
function addPoint(total: ServicePoint, sample: SwarmResourcePoint, expected?: Set<string>) {
    const canAdd = (ids: string[], count: number, seen: string[]) => {
        const used = new Set(seen)
        return Array.isArray(ids) && ids.length === count && count > 0 && new Set(ids).size === count
            && ids.every(id => typeof id === 'string' && id && !used.has(id) && (!expected || expected.has(id)))
    }

    if (sample.cpuTasks && canAdd(sample.cpuTasks, sample.cpuSamples, total.cpuTasks)) {
        total.cpuCores += sample.cpuCores
        total.cpuSamples += sample.cpuSamples
        total.cpuTasks.push(...sample.cpuTasks)
        total.ts = Math.max(total.ts, sample.ts)
    }
    if (sample.memoryTasks && canAdd(sample.memoryTasks, sample.memorySamples, total.memoryTasks)) {
        total.memoryBytes += sample.memoryBytes
        total.memorySamples += sample.memorySamples
        total.memoryTasks.push(...sample.memoryTasks)
        total.ts = Math.max(total.ts, sample.ts)
    }
}

// 判断两组任务是否相同，忽略顺序。
function sameTasks(a: string[], b: string[]) {
    const ids = new Set(b)
    return a.length === b.length && a.every(id => ids.has(id))
}
