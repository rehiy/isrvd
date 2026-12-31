import type { DockerContainerStats, DockerNativeStats, MonitorContainerRecord, SystemInfo } from '@/service/types'

type ContainerChartValues = Pick<DockerContainerStats, 'cpuPercent' | 'memoryPercent' | 'networkRx' | 'networkTx' | 'blockRead' | 'blockWrite'>

// 判断是否为有效的用量数值
const validResourceValue = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value) && value >= 0

// 返回资源进度条宽度，无效值为 0，最大 100%。
export function resourceMeterWidth(value: number | null | undefined): string {
    return (validResourceValue(value) ? Math.min(100, value) : 0) + '%'
}

// 提取容器 CPU 和内存用量，兼容归一化与 Docker 原始格式，无效值为 null。
export function containerResourceValues(record: MonitorContainerRecord): { cpuPercent: number | null; cpuCores: number | null; memoryUsage: number | null; memoryLimit: number | null } {
    const data = record.data
    if ('cpuPercent' in data) {
        return {
            cpuPercent: validResourceValue(data.cpuPercent) ? data.cpuPercent : null,
            cpuCores: validResourceValue(data.cpuCores) && Number.isInteger(data.cpuCores) && data.cpuCores > 0 ? data.cpuCores : null,
            memoryUsage: validResourceValue(data.memoryUsage) ? data.memoryUsage : null,
            memoryLimit: validResourceValue(data.memoryLimit) && data.memoryLimit > 0 ? data.memoryLimit : null,
        }
    }
    const cpu = data.cpu_stats
    const previous = data.precpu_stats
    const currentCPU = cpu?.cpu_usage?.total_usage
    const previousCPU = previous?.cpu_usage?.total_usage
    const currentSystem = cpu?.system_cpu_usage
    const previousSystem = previous?.system_cpu_usage
    const onlineCores = cpu?.online_cpus
    const cpuCores = validResourceValue(onlineCores) && Number.isInteger(onlineCores) && onlineCores > 0
        ? onlineCores : cpu?.cpu_usage?.percpu_usage?.length || null
    const cores = cpuCores ?? 1
    let cpuPercent: number | null = null
    if (validResourceValue(currentCPU) && validResourceValue(previousCPU)
        && validResourceValue(currentSystem) && validResourceValue(previousSystem) && previousSystem > 0
        && currentSystem > previousSystem && currentCPU >= previousCPU && validResourceValue(cores) && cores > 0) {
        cpuPercent = (currentCPU - previousCPU) / (currentSystem - previousSystem) * cores * 100
        if (!validResourceValue(cpuPercent)) {
            cpuPercent = null
        }
    }
    const memory = data.memory_stats
    return {
        cpuPercent,
        cpuCores,
        memoryUsage: nativeMemoryUsage(memory),
        memoryLimit: validResourceValue(memory?.limit) && memory.limit > 0 ? memory.limit : null,
    }
}

// 提取图表所需的容器指标，Docker 原始格式会先换算百分比并累加各设备。
export function containerHistoryValues(record: MonitorContainerRecord): ContainerChartValues {
    const data = record.data
    if ('cpuPercent' in data) {
        return data
    }
    const cpu = data.cpu_stats
    const previous = data.precpu_stats
    const cpuDelta = (cpu?.cpu_usage?.total_usage || 0) - (previous?.cpu_usage?.total_usage || 0)
    const systemDelta = (cpu?.system_cpu_usage || 0) - (previous?.system_cpu_usage || 0)
    const cores = cpu?.online_cpus || cpu?.cpu_usage?.percpu_usage?.length || 1
    const memory = data.memory_stats
    const used = nativeMemoryUsage(memory) ?? 0
    const values = {
        cpuPercent: systemDelta > 0 && cpuDelta > 0 ? cpuDelta / systemDelta * cores * 100 : 0,
        memoryPercent: memory?.limit ? used / memory.limit * 100 : 0,
        networkRx: 0, networkTx: 0, blockRead: 0, blockWrite: 0,
    }
    for (const network of Object.values(data.networks || {})) {
        values.networkRx += network.rx_bytes || 0
        values.networkTx += network.tx_bytes || 0
    }
    for (const block of data.blkio_stats?.io_service_bytes_recursive || []) {
        if (block.op.toLowerCase() === 'read') {
            values.blockRead += block.value
        } else if (block.op.toLowerCase() === 'write') {
            values.blockWrite += block.value
        }
    }
    return values
}

interface MonitorWindowHistory {
    ts: number[]
    labels: string[]
}

// 格式化字节数或每秒字节速率。
export const formatMonitorBytes = (bytes: number, rate = false): string => {
    if (!bytes || bytes < 0) {
        return rate ? '0 B/s' : '0 B'
    }
    const units = rate ? ['B/s', 'KB/s', 'MB/s', 'GB/s'] : ['B', 'KB', 'MB', 'GB', 'TB']
    let unitIndex = 0
    let value = bytes
    while (value >= 1024 && unitIndex < units.length - 1) {
        value /= 1024
        unitIndex++
    }
    return `${value.toFixed(1)} ${units[unitIndex]}`
}

// 返回各逻辑核心使用率的平均值，没有数据时为 null。
export function hostCpuUsage(system?: SystemInfo): number | null {
    const samples = system?.cpuPercent
    return samples?.length ? samples.reduce((sum, value) => sum + value, 0) / samples.length : null
}

// 计算保留一位小数的使用百分比。
export function usagePercent(used: number, total: number): number {
    if (!total) {
        return 0
    }
    return parseFloat(((used / total) * 100).toFixed(1))
}

// 返回容量使用百分比和“已用 / 总量”文本。
export function monitorCapacity(used?: number, total?: number) {
    return used !== undefined && total ? {
        percent: usagePercent(used, total),
        detail: `${formatMonitorBytes(used)} / ${formatMonitorBytes(total)}`
    } : { percent: null, detail: '' }
}

type UsageLevel = 'normal' | 'warn' | 'danger'

// 按 70% 和 90% 阈值划分使用率等级。
export function usageLevel(pct: number | null): UsageLevel {
    if (pct !== null && pct >= 90) {
        return 'danger'
    }
    if (pct !== null && pct >= 70) {
        return 'warn'
    }
    return 'normal'
}

// 返回使用率等级对应的文字颜色类。
export function semanticColor(pct: number): string {
    return { danger: 'text-red-500', warn: 'text-amber-500', normal: 'text-emerald-500' }[usageLevel(pct)]
}

// 将 Unix 秒级时间戳格式化为时分秒。
export function monitorTimeLabel(ts: number): string {
    const t = new Date(ts * 1000)
    return `${t.getHours().toString().padStart(2, '0')}:${t.getMinutes().toString().padStart(2, '0')}:${t.getSeconds().toString().padStart(2, '0')}`
}

// 追加一个采样点，并移除超出时间窗口的旧数据。
export function appendMonitorPoint(
    history: MonitorWindowHistory,
    ts: number,
    rangeSeconds: number,
    appendValues: () => void,
    trimValues: (count: number) => void
): void {
    history.ts.push(ts)
    history.labels.push(monitorTimeLabel(ts))
    appendValues()
    trimMonitorHistory(history, ts, rangeSeconds, trimValues)
}

// ─── 辅助函数 ───

// 计算扣除文件缓存后的 Docker 内存用量，数据无效时为 null。
function nativeMemoryUsage(memory: DockerNativeStats['memory_stats']): number | null {
    const cache = memory?.stats?.total_inactive_file ?? memory?.stats?.inactive_file ?? 0
    return validResourceValue(memory?.usage) && validResourceValue(cache) ? Math.max(0, memory.usage - cache) : null
}

// 移除时间窗口之前的采样，并通知调用方同步裁剪数值序列。
function trimMonitorHistory(
    history: MonitorWindowHistory,
    latestTs: number,
    rangeSeconds: number,
    trimValues: (count: number) => void
): void {
    if (rangeSeconds <= 0 || history.ts.length === 0) {
        return
    }

    const cutoff = latestTs - rangeSeconds
    let trimCount = 0
    while (trimCount < history.ts.length && history.ts[trimCount] < cutoff) {
        trimCount++
    }
    if (trimCount === 0) {
        return
    }

    history.ts.splice(0, trimCount)
    history.labels.splice(0, trimCount)
    trimValues(trimCount)
}
