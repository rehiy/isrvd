import { defineStore } from 'pinia'
import { ref, reactive } from 'vue'

import type { BootstrapData, LinkConfig, SystemProbe } from '@/service/types'

/**
 * 系统 Store
 *
 * 持有服务可用性、版本信息、系统配置等运行时状态。
 * 数据通过 apply(data) 由 portal 统一注入，不直接发起网络请求。
 */
export const useSystemStore = defineStore('system', () => {
    // ─── 状态定义 ───

    const initialized = ref(false)
    const title = ref('')
    const serviceAvailability = reactive<Required<SystemProbe>>({
        copilot: false,
        apisix: false,
        caddy: false,
        apisixMonitor: false,
        caddyMonitor: false,
        docker: false,
        swarm: false,
        compose: false,
        node: false,
    })
    const toolbarLinks = ref<LinkConfig[]>([])
    const marketplaceUrl = ref<string>('')
    const openapiEnabled = ref<boolean>(false)
    const maxEditSize = ref<number>(8 << 20)

    // ─── 操作定义 ───

    // apply 将 bootstrap 响应中的 probe 和 config 写入 store
    function apply(data: BootstrapData) {
        const { probe, config } = data
        title.value = config?.title || ''

        if (probe) {
            Object.assign(serviceAvailability, {
                copilot: probe.copilot || false,
                apisix: probe.apisix || false,
                caddy: probe.caddy || false,
                apisixMonitor: probe.apisixMonitor === true,
                caddyMonitor: probe.caddyMonitor === true,
                docker: probe.docker || false,
                swarm: probe.swarm || false,
                compose: probe.compose || false,
                node: probe.node || false,
            })
        }

        if (config) {
            marketplaceUrl.value = config.marketplaceUrl || ''
            openapiEnabled.value = config.openapiEnabled || false
            if (config.maxEditSize > 0) {
                maxEditSize.value = config.maxEditSize
            }
            toolbarLinks.value = config.links || []
        }
    }

    // 判断模块或接口权限；服务不可用时视为无权限
    function hasPerm(module: string, founder: boolean, permissions: string[]): boolean {
        const checkAvailability = (seg: string): boolean => {
            const key = seg as keyof SystemProbe
            return !(key in serviceAvailability && !serviceAvailability[key])
        }

        if (module.includes(' ')) {
            const path = module.split(' ')[1]
            const seg = path?.match(/^\/api\/([^/]+)/)?.[1]
            if (seg && !checkAvailability(seg)) {
                return false
            }
            const gatewayMonitor = path?.match(/^\/api\/monitor\/(apisix|caddy)$/)?.[1]
            if (gatewayMonitor && !checkAvailability(`${gatewayMonitor}Monitor`)) {
                return false
            }
            const composeTarget = path?.match(/^\/api\/compose\/(docker|swarm)$/)?.[1]
            if (composeTarget && !checkAvailability(composeTarget)) {
                return false
            }
            return founder || permissions.includes(module)
        }

        if (!checkAvailability(module)) {
            return false
        }
        if (founder) {
            return true
        }
        return permissions.some(key => {
            const path = key.split(' ')[1]
            return path && (path.startsWith(`/api/${module}/`) || path === `/api/${module}`)
        })
    }

    return {
        // 状态
        initialized,
        title,
        serviceAvailability,
        toolbarLinks,
        marketplaceUrl,
        openapiEnabled,
        maxEditSize,
        // 操作
        apply,
        hasPerm,
    }
})
