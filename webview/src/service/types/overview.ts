import type { DockerContainerStats } from './docker'
import type { AuthInfo } from './account'
import type { LinkConfig } from './system'

// ─── 启动聚合 ───

export interface BootstrapConfig {
    title: string
    maxUploadSize: number
    maxEditSize: number
    marketplaceUrl: string
    openapiEnabled: boolean
    links: LinkConfig[]
}

export interface BootstrapData {
    auth: AuthInfo
    probe?: SystemProbe
    config?: BootstrapConfig
}

// ─── 系统探测 ───

export interface SystemVersionInfo {
    current: string
    latest: string
    hasUpdate: boolean
    release: string
    updaterImage: string
}

export interface SystemProbe {
    copilot: boolean
    apisix: boolean
    caddy: boolean
    apisixMonitor?: boolean
    caddyMonitor?: boolean
    docker: boolean
    swarm: boolean
    compose: boolean
    node: boolean // 多节点管理是否启用（仅中控模式）
}

// ─── 系统统计 ───

export interface SystemNetInterface {
    name: string
    bytesRecv: number
    bytesSent: number
}

export interface SystemDiskPartition {
    device: string
    mountpoint: string
    fstype: string
    used: number
    total: number
}

export interface SystemDiskIO {
    name: string
    readBytes: number
    writeBytes: number
    readCount: number
    writeCount: number
}

export interface SystemGoRuntimeStat {
    version: string
    numCPU: number
    numGoroutine: number
    sys: number
    heapAlloc: number
    heapInuse: number
    heapIdle: number
    heapReleased: number
    heapObjects: number
    heapSys: number
    stackInuse: number
    stackSys: number
    totalAlloc: number
    numGC: number
    lastGC: number
}

export interface SystemCPUProcessor {
    id: number
    packageId: string | null
    coreId: string | null
    model: string
    vendor: string
}

export interface SystemCPUInfo {
    models: string[]
    packages: number | null
    physicalCores: number | null
    logicalCPUs: number | null
    processors: SystemCPUProcessor[]
}

export interface SystemInfo {
    cpu: SystemCPUInfo
    hostName: string
    platform: string
    kernelArch: string
    uptime: number
    cpuCore: number
    cpuCoreLogic: number
    cpuPercent: number[]
    memoryUsed: number
    memoryTotal: number
    diskTotal: number
    diskUsed: number
    netInterface: SystemNetInterface[]
    diskPartition: SystemDiskPartition[]
}

export interface SystemGPU {
    index: number
    deviceKey?: string
    name: string
    vendor: string         // "nvidia" | "amd" | "intel"
    memoryUsed: number
    memoryTotal: number
    utilization: number    // 0-100
    temperature: number    // -1 = N/A
    powerUsage: number     // watts, -1 = N/A
    fanSpeed: number       // percent, -1 = N/A
}

export interface SystemStat {
    system: SystemInfo
    time: string
    timezone: string
    diskIO: SystemDiskIO[]
    gpu: SystemGPU[]
    go: SystemGoRuntimeStat
}

// ─── 监控历史 ───

export interface MonitorHostRecord {
    ts: number
    data: SystemStat
}

export interface DockerNativeStats {
    id?: string
    name?: string
    cpu_stats?: {
        cpu_usage?: { total_usage?: number; percpu_usage?: number[] }
        system_cpu_usage?: number
        online_cpus?: number
    }
    precpu_stats?: DockerNativeStats['cpu_stats']
    memory_stats?: { usage?: number; limit?: number; stats?: Record<string, number> }
    networks?: Record<string, { rx_bytes?: number; tx_bytes?: number }>
    blkio_stats?: { io_service_bytes_recursive?: { op: string; value: number }[] }
}

export interface MonitorContainerRecord {
    ts: number
    container_id?: string
    data: DockerNativeStats | DockerContainerStats
}

export interface ContainerSnapshotSample {
    id: string
    ts: number
    cpuPercent?: number
    cpuCores?: number
    memoryUsage?: number
    memoryLimit?: number
}

export interface ContainerSnapshotResult {
    enabled: boolean
    ts: number
    maxAgeSeconds: number
    samples: ContainerSnapshotSample[]
}
