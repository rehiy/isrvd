/**
 * Store 统一入口
 * 
 * 所有功能都通过 Portal 访问，确保：
 * 1. 统一的初始化流程
 * 2. 统一的拦截器注册
 * 3. 一致的访问接口
 */

export { useConfigStore, configGroups } from './config'
export { useCopilotStore } from './copilot'
export { useLocaleStore } from './locale'
export { useSwarmDeploymentStore } from './swarm-deployment'
export { usePortalStore as usePortal } from './portal'

export type { ConfigGroupMeta } from './config'
