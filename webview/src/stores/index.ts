/**
 * Store 统一入口
 * 
 * 全局共享状态经 Portal 访问，确保统一的初始化流程、拦截器注册和访问接口；
 * 页面级配置草稿 store 与语言 store 由此直接导出。
 */

export { useConfigStore, configGroups } from './config'
export { useLocaleStore } from './locale'
export { usePortalStore as usePortal } from './portal'
