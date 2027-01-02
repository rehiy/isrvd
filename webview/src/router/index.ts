import { createRouter, createWebHashHistory } from 'vue-router'
import type { RouteLocationNormalized, RouteRecordRaw } from 'vue-router'

import { NODE_LIST_PERM, nodeLocation } from '@/helper/node'

declare module 'vue-router' {
  interface RouteMeta {
    centerOnly?: boolean
    permissions?: string[]
  }
}

// 页面路由，meta 中声明标题与所需权限
const routes: RouteRecordRaw[] = [
  {
    path: '/',
    name: 'home',
    redirect: '/overview'
  },
  {
    path: '/overview',
    name: 'overview',
    component: () => import('@/views/overview/index.vue'),
    meta: { title: '资源概览' }
  },
  {
    path: '/local',
    name: 'local',
    redirect: '/local/monitor'
  },
  {
    path: '/local/monitor',
    name: 'local-monitor',
    component: () => import('@/views/local/monitor.vue'),
    meta: { title: '系统监控', permissions: ['GET /api/monitor/host'] }
  },
  {
    path: '/local/process',
    name: 'local-process',
    component: () => import('@/views/local/process.vue'),
    meta: { title: '进程管理' }
  },
  {
    path: '/local/explorer',
    name: 'local-explorer',
    component: () => import('@/views/local/explorer.vue'),
    meta: { title: '文件管理', permissions: ['GET /api/filer/files'] }
  },
  {
    path: '/local/shell',
    name: 'local-shell',
    component: () => import('@/views/local/shell.vue'),
    meta: { title: 'Shell 终端', permissions: ['GET /api/shell'] }
  },
  {
    path: '/remote',
    name: 'remote',
    redirect: '/remote/hosts'
  },
  {
    path: '/remote/hosts',
    name: 'remote-hosts',
    component: () => import('@/views/remote/hosts.vue'),
    meta: { title: '主机连接' }
  },
  {
    path: '/remote/rdp/:id',
    name: 'remote-rdp',
    component: () => import('@/views/remote/rdp.vue'),
    meta: { title: '远程桌面', permissions: ['GET /api/remote/rdp/:id'] }
  },
  {
    path: '/remote/vnc/:id',
    name: 'remote-vnc',
    component: () => import('@/views/remote/vnc.vue'),
    meta: { title: '远程桌面', permissions: ['GET /api/remote/vnc/:id'] }
  },
  {
    path: '/remote/ssh/:id',
    name: 'remote-ssh',
    component: () => import('@/views/remote/ssh.vue'),
    meta: { title: 'SSH 客户端', permissions: ['GET /api/remote/ssh/:id'] }
  },
  {
    path: '/remote/credentials',
    name: 'remote-credentials',
    component: () => import('@/views/remote/credentials.vue'),
    meta: { title: '认证凭据' }
  },
  {
    path: '/node',
    name: 'node',
    redirect: '/node/access',
    meta: { centerOnly: true, permissions: [NODE_LIST_PERM] },
    children: [
      {
        path: 'access',
        name: 'node-access',
        component: () => import('@/views/node/nodes.vue'),
        meta: { title: '节点管理' }
      },
      {
        path: 'portmaps',
        name: 'node-portmaps',
        component: () => import('@/views/node/portmaps.vue'),
        meta: { title: '端口转发' }
      }
    ]
  },
  {
    path: '/apisix',
    name: 'apisix',
    redirect: '/apisix/routes'
  },
  {
    path: '/apisix/routes',
    name: 'apisix-routes',
    component: () => import('@/views/apisix/routes.vue'),
    meta: { title: 'APISIX 路由', permissions: ['GET /api/apisix/routes'] }
  },
  {
    path: '/apisix/upstreams',
    name: 'apisix-upstreams',
    component: () => import('@/views/apisix/upstreams.vue'),
    meta: { title: 'APISIX 上游', permissions: ['GET /api/apisix/upstreams'] }
  },
  {
    path: '/apisix/plugin-configs',
    name: 'apisix-plugin-configs',
    component: () => import('@/views/apisix/plugin-configs.vue'),
    meta: { title: 'APISIX 插件配置', permissions: ['GET /api/apisix/plugin-configs'] }
  },
  {
    path: '/apisix/ssls',
    name: 'apisix-ssls',
    component: () => import('@/views/apisix/ssls.vue'),
    meta: { title: 'APISIX SSL 证书', permissions: ['GET /api/apisix/ssls'] }
  },
  {
    path: '/apisix/consumers',
    name: 'apisix-consumers',
    component: () => import('@/views/apisix/consumers.vue'),
    meta: { title: 'APISIX 消费者', permissions: ['GET /api/apisix/consumers'] }
  },
  {
    path: '/apisix/whitelist',
    name: 'apisix-whitelist',
    component: () => import('@/views/apisix/whitelist.vue'),
    meta: { title: '访问授权', permissions: ['GET /api/apisix/whitelist'] }
  },
  {
    path: '/caddy',
    name: 'caddy',
    redirect: '/caddy/routes'
  },
  {
    path: '/caddy/routes',
    name: 'caddy-routes',
    component: () => import('@/views/caddy/routes.vue'),
    meta: { title: 'Caddy 路由' }
  },
  {
    path: '/caddy/servers',
    name: 'caddy-servers',
    component: () => import('@/views/caddy/servers.vue'),
    meta: { title: 'Caddy 服务' }
  },
  {
    path: '/caddy/certs',
    name: 'caddy-certs',
    component: () => import('@/views/caddy/certs.vue'),
    meta: { title: 'Caddy SSL 证书' }
  },
  {
    path: '/caddy/global',
    name: 'caddy-global',
    component: () => import('@/views/caddy/global.vue'),
    meta: { title: '全局选项' }
  },
  {
    path: '/caddy/basic-auth',
    name: 'caddy-basic-auth',
    component: () => import('@/views/caddy/basic-auth.vue'),
    meta: { title: '基础认证' }
  },
  {
    path: '/caddy/raw',
    name: 'caddy-raw',
    component: () => import('@/views/caddy/raw.vue'),
    meta: { title: '原始配置' }
  },
  {
    path: '/docker',
    name: 'docker',
    redirect: '/docker/containers'
  },
  {
    path: '/docker/containers',
    name: 'docker-containers',
    component: () => import('@/views/docker/containers.vue'),
    meta: { title: '容器' }
  },
  {
    path: '/docker/container/:id',
    name: 'docker-container',
    component: () => import('@/views/docker/container.vue'),
    meta: { title: '容器详情', permissions: ['GET /api/docker/container/:id'] }
  },
  {
    path: '/docker/container/:id/stats',
    name: 'docker-container-stats',
    component: () => import('@/views/docker/container-stats.vue'),
    meta: { title: '容器监控' }
  },
  {
    path: '/docker/container/:id/logs',
    name: 'docker-container-logs',
    component: () => import('@/views/docker/container-logs.vue'),
    meta: { title: '容器日志', permissions: ['GET /api/docker/container/:id/logs'] }
  },
  {
    path: '/docker/container/:id/exec',
    name: 'docker-container-exec',
    component: () => import('@/views/docker/container-exec.vue'),
    meta: { title: '容器终端' }
  },
  {
    path: '/docker/images',
    name: 'docker-images',
    component: () => import('@/views/docker/images.vue'),
    meta: { title: '镜像' }
  },
  {
    path: '/docker/image/:id',
    name: 'docker-image',
    component: () => import('@/views/docker/image.vue'),
    meta: { title: '镜像详情' }
  },
  {
    path: '/docker/networks',
    name: 'docker-networks',
    component: () => import('@/views/docker/networks.vue'),
    meta: { title: '网络' }
  },
  {
    path: '/docker/network/:id',
    name: 'docker-network',
    component: () => import('@/views/docker/network.vue'),
    meta: { title: '网络详情' }
  },
  {
    path: '/docker/volumes',
    name: 'docker-volumes',
    component: () => import('@/views/docker/volumes.vue'),
    meta: { title: '数据卷' }
  },
  {
    path: '/docker/volume/:name',
    name: 'docker-volume',
    component: () => import('@/views/docker/volume.vue'),
    meta: { title: '数据卷详情' }
  },
  {
    path: '/docker/registries',
    name: 'docker-registries',
    component: () => import('@/views/docker/registries.vue'),
    meta: { title: '镜像仓库' }
  },
  {
    path: '/swarm',
    name: 'swarm',
    redirect: '/swarm/nodes'
  },
  {
    path: '/swarm/nodes',
    name: 'swarm-nodes',
    component: () => import('@/views/swarm/nodes.vue'),
    meta: { title: 'Swarm 节点' }
  },
  {
    path: '/swarm/node/:id',
    name: 'swarm-node',
    component: () => import('@/views/swarm/node.vue'),
    meta: { title: 'Swarm 节点详情' }
  },
  {
    path: '/swarm/services',
    name: 'swarm-services',
    component: () => import('@/views/swarm/services.vue'),
    meta: { title: 'Swarm 服务' }
  },
  {
    path: '/swarm/service/:id',
    name: 'swarm-service',
    component: () => import('@/views/swarm/service.vue'),
    meta: { title: 'Swarm 服务详情' }
  },
  {
    path: '/swarm/service/:id/logs',
    name: 'swarm-service-logs',
    component: () => import('@/views/swarm/service-logs.vue'),
    meta: { title: '服务日志', permissions: ['GET /api/swarm/service/:id/logs'] }
  },
  {
    path: '/swarm/tasks',
    name: 'swarm-tasks',
    component: () => import('@/views/swarm/tasks.vue'),
    meta: { title: 'Swarm 任务' }
  },
  {
    path: '/compose/marketplace',
    name: 'compose-marketplace',
    component: () => import('@/views/compose/marketplace.vue'),
    meta: { title: '应用市场', permissions: ['POST /api/compose/docker', 'POST /api/compose/swarm'] }
  },
  {
    path: '/compose/docker',
    name: 'compose-docker',
    component: () => import('@/views/compose/deploy.vue'),
    props: { target: 'docker' },
    meta: { title: '单机容器', permissions: ['POST /api/compose/docker'] }
  },
  {
    path: '/compose/swarm',
    name: 'compose-swarm',
    component: () => import('@/views/compose/deploy.vue'),
    props: { target: 'swarm' },
    meta: { title: 'Swarm 服务', permissions: ['POST /api/compose/swarm'] }
  },
  {
    path: '/metrics',
    name: 'metrics',
    redirect: '/system/config/metrics',
    meta: { title: '监控指标', permissions: ['metrics'] }
  },
  {
    path: '/cron',
    name: 'cron',
    redirect: '/cron/jobs'
  },
  {
    path: '/cron/jobs',
    name: 'cron-jobs',
    component: () => import('@/views/cron/jobs.vue'),
    meta: { title: '计划任务' }
  },
  {
    path: '/account/members',
    name: 'account-members',
    component: () => import('@/views/account/members.vue'),
    meta: { title: '用户管理', centerOnly: true, permissions: ['GET /api/account/members'] }
  },
  {
    path: '/account/password',
    name: 'account-password',
    component: () => import('@/views/account/password.vue'),
    meta: { title: '账号安全' }
  },
  {
    path: '/account/passkeys',
    name: 'account-passkeys',
    component: () => import('@/views/account/passkeys.vue'),
    meta: { title: 'Passkey' }
  },
  {
    path: '/account/apikey',
    name: 'account-apikey',
    component: () => import('@/views/account/apikey.vue'),
    meta: { title: 'API 令牌' }
  },
  {
    path: '/system/config',
    component: () => import('@/views/system/config.vue'),
    redirect: '/system/config/service',
    meta: { permissions: ['GET /api/system/config', 'PUT /api/system/config'] },
    children: [
      {
        path: 'service',
        name: 'config-service',
        component: () => import('@/views/system/config/service.vue'),
        meta: { title: '基础服务' }
      },
      {
        path: 'auth',
        name: 'config-auth',
        component: () => import('@/views/system/config/auth.vue'),
        meta: { title: '登录认证', centerOnly: true }
      },
      {
        path: 'gateway',
        name: 'config-gateway',
        component: () => import('@/views/system/config/gateway.vue'),
        meta: { title: '网关容器' }
      },
      {
        path: 'alert',
        name: 'config-alert',
        component: () => import('@/views/system/config/alert.vue'),
        meta: { title: '告警通知' }
      },
      {
        path: 'metrics',
        name: 'config-metrics',
        component: () => import('@/views/system/config/metrics.vue'),
        meta: { title: '监控指标', permissions: ['GET /api/system/config', 'PUT /api/system/config', 'metrics'] }
      },
      {
        path: 'integrations',
        name: 'config-integrations',
        component: () => import('@/views/system/config/integrations.vue'),
        meta: { title: '扩展集成' }
      }
    ]
  },
  {
    path: '/system/audit/logs',
    name: 'system-audit-logs',
    component: () => import('@/views/system/audit-logs.vue'),
    meta: { title: '操作审计', permissions: ['GET /api/system/audit/logs'] }
  },
]

// Hash 路由创建时会记住入口地址。先按相对 API 的目录修正误输的页面名，保留查询参数和路由。
if (!window.location.pathname.endsWith('/')) {
  window.history.replaceState(window.history.state, '', './' + window.location.search + window.location.hash)
}

// 使用 hash 模式，无需服务端配置
const router = createRouter({
  history: createWebHashHistory(),
  routes
})

type HasPermission = (permission: string) => boolean

// 安装权限守卫，无权访问的页面跳转到概览。
export function setRouterGuard(hasPerm: HasPermission, ready: () => boolean) {
  router.beforeEach(to => canAccessRoute(to, ready() ? hasPerm : undefined) || '/overview')
}

// 初始导航可能先于启动鉴权，权限返回后页面挂载前再使用同一规则检查。
export function canAccessRoute(to: Pick<RouteLocationNormalized, 'path' | 'meta'>, hasPerm?: HasPermission, nodeId = nodeLocation().id): boolean {
  // 视角由页面路径决定，无需等待登录或 bootstrap，冷启动也不能挂载中控管理页面
  if (nodeId && to.meta.centerOnly) {
    return false
  }

  if (!hasPerm) {
    return true
  }

  const permissions = to.meta.permissions
  if (permissions) {
    return permissions.some(hasPerm)
  }

  // 从前端路由路径提取模块名（/<module>/...）
  const module = to.path.match(/^\/([^/]+)/)?.[1]
  return !module || ['overview', 'account', 'local'].includes(module) || hasPerm(module)
}

export default router
