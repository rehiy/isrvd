<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CaddyHandler, CaddyRoute, CaddyRouteSnapshot, CaddyServerInfo } from '@/service/types'

import PageSearch from '@/component/page-search.vue'
import PageState from '@/component/page-state.vue'

import RouteEditModal from './widget/route-edit-modal.vue'

// 处理器类型名称
const handlerLabels = new Map([
    ['reverse_proxy', '反向代理'],
    ['file_server', '文件服务'],
    ['static_response', '静态响应'],
    ['rewrite', 'URI 重写'],
    ['raw', '原始 JSON']
])

// 转义用户数据，用于拼接确认框内容
const escapeHTML = (value: string) => value.replace(/[&<>"']/g, char => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;'
})[char] || char)

type RouteListRow =
    | { type: 'host'; key: string; host: string; count: number }
    | { type: 'route'; key: string; host: string; grouped: boolean; route: RouteWithServer }

type RouteWithServer = CaddyRoute & {
    serverID: string
    serverName: string
}

@Component({
    components: { PageSearch, PageState, RouteEditModal }
})
class CaddyRoutes extends Vue {
    portal = usePortal()

    @Ref readonly editModalRef!: InstanceType<typeof RouteEditModal>

    routes: RouteWithServer[] = []
    failedServers: string[] = []
    snapshots: Record<string, CaddyRouteSnapshot> = {}
    servers: CaddyServerInfo[] = []
    loading = false
    searchText = ''
    collapsedHosts: string[] = []
    loadRequestID = 0
    viewMode = 'order'
    movingRoute: { serverName: string; index: number; offset: number } | null = null

    // 是否正在调整路由顺序
    get moving() {
        return this.movingRoute !== null
    }

    // 是否可查询 Caddy 服务列表
    get canListServers() {
        return this.portal.hasPerm('GET /api/caddy/servers')
    }

    // 可筛选的服务
    get routeServerOptions() {
        if (this.servers.length > 0) {
            return this.servers.map(server => ({ id: server.id, name: server.name }))
        }
        return [{ id: 'srv0', name: 'srv0' }]
    }

    // 返回匹配搜索词的路由。
    get filteredRoutes() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.routes
        }
        return this.routes.filter((r: RouteWithServer) => {
            const m = r.match?.[0]
            const handler = this.getTerminalHandler(r)
            const ups = (handler?.upstreams as Array<{ dial: string }> | undefined) || []
            return (
                (m?.host || []).some((s: string) => s.toLowerCase().includes(keyword)) ||
                (m?.path || []).some((s: string) => s.toLowerCase().includes(keyword)) ||
                r.serverName.toLowerCase().includes(keyword) ||
                ups.some(upstream => upstream.dial?.toLowerCase().includes(keyword)) ||
                String(handler?.root || '').toLowerCase().includes(keyword) ||
                (handler?.handler || '').toLowerCase().includes(keyword)
            )
        })
    }

    // 生成列表行：按执行顺序平铺，或按域名分组；含多个域名的路由会出现在每个分组。
    get routeListRows(): RouteListRow[] {
        if (this.viewMode === 'order') {
            return this.filteredRoutes.map(route => ({
                type: 'route', key: `${route.serverID}-${route.index}`, host: this.getRouteHosts(route), grouped: false, route
            }))
        }
        const allEntries = this.routes.flatMap(route =>
            this.getRouteGroupHosts(route).map(host => ({ host, route }))
        )
        const grouped = allEntries.length > 0
        const entries = this.filteredRoutes.flatMap(route =>
            this.getRouteGroupHosts(route).map(host => ({ host, route }))
        )
        if (grouped) {
            entries.sort((a, b) => {
                const hostCompare = a.host.localeCompare(b.host)
                const serverCompare = a.route.serverName.localeCompare(b.route.serverName)
                return hostCompare || serverCompare || a.route.index - b.route.index
            })
        }
        const counts = new Map<string, number>()
        for (const { host } of entries) {
            counts.set(host, (counts.get(host) || 0) + 1)
        }
        const rows: RouteListRow[] = []
        let previousHost = ''
        for (const { host, route } of entries) {
            if (grouped && host !== previousHost) {
                rows.push({ type: 'host', key: `host-${host}`, host, count: counts.get(host) || 0 })
                previousHost = host
            }
            rows.push({ type: 'route', key: `route-${route.serverID}-${host}-${route.index}`, host, grouped, route })
        }
        return rows
    }

    // 加载各服务的路由快照，单个服务失败不影响其他服务。
    async loadRoutes() {
        const requestID = ++this.loadRequestID
        this.loading = true
        this.routes = []
        this.failedServers = []
        this.snapshots = {}
        this.collapsedHosts = []
        try {
            if (this.canListServers) {
                try {
                    const servers = (await api.caddyServerList()).payload || []
                    if (requestID !== this.loadRequestID) {
                        return
                    }
                    this.servers = servers
                } catch {
                    if (requestID !== this.loadRequestID) {
                        return
                    }
                    this.servers = []
                }
            } else {
                this.servers = []
            }
            const servers = this.routeServerOptions
            const results = await Promise.allSettled(servers.map(async server => {
                const snapshot = (await api.caddyRouteSnapshot(server.name)).payload || { routes: [], revision: '' }
                return { server, snapshot }
            }))
            if (requestID !== this.loadRequestID) {
                return
            }
            this.failedServers = servers.filter((_, i) => results[i].status === 'rejected').map(server => server.name)
            const routesByServer = results.flatMap(result => result.status === 'fulfilled' ? [result.value] : [])
            this.snapshots = Object.fromEntries(routesByServer.map(({ server, snapshot }) => [server.name, snapshot]))
            this.routes = routesByServer.flatMap(({ server, snapshot }) =>
                snapshot.routes.map(route => ({ ...route, serverID: server.id, serverName: server.name }))
            )
            this.collapsedHosts = []
        } finally {
            if (requestID === this.loadRequestID) {
                this.loading = false
            }
        }
    }

    // 展开或收起域名分组
    toggleHost(host: string) {
        this.collapsedHosts = this.collapsedHosts.includes(host)
            ? this.collapsedHosts.filter(item => item !== host)
            : [...this.collapsedHosts, host]
    }

    // 判断路由能否上移或下移，仅在顺序视图且未搜索时可用
    canMove(route: RouteWithServer, offset: number) {
        const snapshot = this.snapshots[route.serverName]
        const target = route.index + offset
        return this.viewMode === 'order' && !this.searchText.trim() && !this.loading && !this.moving &&
            !!snapshot?.revision && target >= 0 && target < snapshot.routes.length
    }

    // 判断是否为正在移动的路由
    isMovingRoute(route: RouteWithServer, offset: number) {
        const move = this.movingRoute
        return move?.serverName === route.serverName && move.index === route.index && move.offset === offset
    }

    // 调整路由的执行顺序，并携带版本号防止覆盖并发修改。
    async moveRoute(route: RouteWithServer, offset: number) {
        if (!this.canMove(route, offset)) {
            return
        }
        this.movingRoute = { serverName: route.serverName, index: route.index, offset }
        try {
            await api.caddyRouteMove(route.index, {
                index: route.index + offset, revision: this.snapshots[route.serverName].revision
            }, route.serverName)
            this.portal.showNotification('success', this.$t('路由顺序已更新'))
        } finally {
            this.movingRoute = null
            await this.loadRoutes()
        }
    }

    // 路由匹配的域名
    getRouteHosts(r: CaddyRoute) {
        const hosts = r.match?.[0]?.host || []
        return hosts.length ? hosts.join(', ') : '*'
    }

    // 路由分组使用的域名
    getRouteGroupHosts(r: CaddyRoute) {
        const hosts = r.match?.[0]?.host || []
        return hosts.length ? [...new Set(hosts)] : ['*']
    }

    // 路由匹配的路径
    getRoutePaths(r: CaddyRoute) {
        const paths = r.match?.[0]?.path || []
        return paths.length ? paths.join(', ') : '/*'
    }

    // 路由匹配的请求方法
    getRouteMethods(r: CaddyRoute) {
        const methods = r.match?.[0]?.method || []
        return methods.length ? methods.join(' ') : 'ANY'
    }

    // 处理器类型名称
    getHandlerKindLabel(kind?: string) {
        const label = handlerLabels.get(kind || '')
        return label ? this.$t(label) : kind || '-'
    }

    // 路由中最后执行的处理器
    getTerminalHandler(r: CaddyRoute): CaddyHandler | undefined {
        if (!r.handle?.length) {
            return undefined
        }
        return r.handle[r.handle.length - 1]
    }

    // 返回终端处理器的目标摘要。
    getHandlerSummary(r: CaddyRoute) {
        const h = this.getTerminalHandler(r)
        if (!h) {
            return '-'
        }
        switch (h.handler) {
            case 'reverse_proxy': {
                const ups = (h.upstreams as Array<{ dial: string }> | undefined) || []
                return ups.map(u => u.dial || '').filter(Boolean).join(', ') || '-'
            }
            case 'file_server': return (h.root as string) || '-'
            case 'static_response': return `${h.status_code || 200}${h.body ? ' +' : ''}`
        }
        return this.$t('(自定义)')
    }

    // 处理器标签的配色
    getHandlerTagClass(r: CaddyRoute) {
        const kind = this.getTerminalHandler(r)?.handler
        if (kind === 'reverse_proxy') {
            return 'bg-indigo-50 text-indigo-700'
        }
        if (kind === 'file_server' || kind === 'static_response') {
            return 'bg-indigo-50 text-indigo-700'
        }
        return 'bg-slate-100 text-slate-500'
    }

    // 确认后删除路由，并携带版本号防止误删已变化的路由。
    deleteRoute(route: RouteWithServer) {
        const serverName = escapeHTML(route.serverName)
        const revision = this.snapshots[route.serverName]?.revision
        this.portal.showConfirm({
            title: this.$t('删除路由'),
            message: this.$t('确定要删除服务 <strong class="text-slate-900">{0}</strong> 下的路由 <strong class="text-slate-900">#{1}</strong> 吗？此操作不可恢复。', serverName, route.index),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.caddyRouteDelete(route.index, route.serverName, revision)
                this.portal.showNotification('success', this.$t('删除成功'))
                this.loadRoutes()
            }
        })
    }

    mounted() {
        this.loadRoutes()
    }
}

export default toNative(CaddyRoutes)
</script>

<template>
  <div class="page">
    <div class="page-toolbar">
      <!-- 桌面端 -->
      <div class="toolbar-desktop flex-wrap gap-3">
        <div class="title-group">
          <div class="page-icon bg-indigo-500"><i class="fas fa-route text-white"></i></div>
          <div class="min-w-0"><h1 class="title-text">{{ $t('路由') }}</h1><p class="title-subtitle-truncate">{{ $t('配置请求匹配规则与处理器，支持多种转发方式') }}</p></div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="caddy-routes" :placeholder="$t('请输入搜索关键词...')" focus-color="indigo" type-to-search />
          <select v-model="viewMode" class="select-sm" :aria-label="$t('路由视图')" :disabled="moving">
            <option value="order">{{ $t('执行顺序') }}</option>
            <option value="host">{{ $t('按域名分组') }}</option>
          </select>
          <button class="btn btn-secondary" :disabled="loading || moving" :aria-busy="loading" @click="loadRoutes()"><i :class="loading ? 'fas fa-spinner fa-spin' : 'fas fa-rotate'" aria-hidden="true"></i>{{ $t('刷新') }}</button>
          <button v-if="portal.hasPerm('POST /api/caddy/route')" class="btn btn-indigo" :disabled="loading || moving" @click="editModalRef?.show(null)"><i class="fas fa-plus"></i>{{ $t('新建路由') }}</button>
        </div>
      </div>
      <!-- 移动端 -->
      <div class="toolbar-mobile mb-3">
        <div class="title-group flex-1">
          <div class="page-icon bg-indigo-500"><i class="fas fa-route text-white"></i></div>
          <div class="min-w-0">
            <h1 class="title-text">{{ $t('路由') }}</h1>
            <p class="title-subtitle-truncate">{{ $t('配置匹配规则与处理器') }}</p>
          </div>
        </div>
        <div class="action-group-sm">
          <button class="btn btn-secondary btn-square" :disabled="loading || moving" :aria-busy="loading" :title="$t('刷新')" @click="loadRoutes()">
            <i class="fas text-sm" :class="loading ? 'fa-spinner fa-spin' : 'fa-rotate'" aria-hidden="true"></i>
          </button>
          <button v-if="portal.hasPerm('POST /api/caddy/route')" class="btn btn-indigo btn-square" :disabled="loading || moving" :title="$t('新建路由')" @click="editModalRef?.show(null)">
            <i class="fas fa-plus text-sm"></i>
          </button>
        </div>
      </div>
      <div class="mobile-search inline-info -mx-4 -mb-3 border-b-0">
        <PageSearch v-model="searchText" class="min-w-0 flex-1" search-key="caddy-routes" :placeholder="$t('请输入搜索关键词...')" width-class="w-full" focus-color="indigo" />
        <select v-model="viewMode" class="select-sm" :aria-label="$t('路由视图')" :disabled="moving">
          <option value="order">{{ $t('执行顺序') }}</option>
          <option value="host">{{ $t('按域名分组') }}</option>
        </select>
      </div>
    </div>
    <p v-if="failedServers.length" role="status" class="px-4 py-2 text-sm text-amber-700">{{ $t('以下服务的路由加载失败') }} · {{ failedServers.join(', ') }}</p>
    <PageState v-if="loading" loading />
    <PageState v-else-if="filteredRoutes.length === 0" icon="fa-route" :title="routes.length === 0 ? $t('暂无路由') : $t('未找到匹配路由')" :description="routes.length === 0 ? $t('点击「新建路由」开始创建') : $t('尝试更换关键词或清空搜索条件')" />
    <template v-else>
      <!-- 桌面端表格 -->
      <div class="card-table card-table-desktop">
        <table class="data-table">
          <thead>
            <tr class="data-table-heading">
              <th class="th">Host</th>
              <th class="th">{{ $t('执行顺序') }}</th>
              <th class="th">{{ $t('服务') }}</th>
              <th class="th">Path</th>
              <th class="th">Method</th>
              <th class="th">{{ $t('类型') }}</th>
              <th class="th">{{ $t('处理器') }}</th>
              <th class="th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="data-table-body">
            <template v-for="row in routeListRows" :key="row.key">
              <tr v-if="row.type === 'host'" class="bg-slate-50">
                <td colspan="8" class="px-4 py-2">
                  <button type="button" class="flex w-full items-center gap-2 text-left" :aria-expanded="!collapsedHosts.includes(row.host)" @click="toggleHost(row.host)">
                    <i class="fas fa-chevron-right text-slate-400 text-xs transition-transform" :class="{ 'rotate-90': !collapsedHosts.includes(row.host) }"></i>
                    <i class="fas fa-globe text-teal-500 text-xs"></i>
                    <span class="text-xs text-slate-400">Host</span>
                    <span :class="row.host === '*' ? 'text-slate-400' : 'text-teal-600 font-medium'" class="text-sm">{{ row.host }}</span>
                    <span class="ml-auto text-xs text-slate-400">{{ $t('共') }} <span class="font-medium text-slate-600">{{ row.count }}</span> {{ $t('条') }}</span>
                  </button>
                </td>
              </tr>
              <tr v-else v-show="!row.grouped || !collapsedHosts.includes(row.host)" class="data-table-row">
                <td class="td-resource">
                  <div class="inline-info">
                    <div class="row-icon bg-indigo-400 flex-shrink-0">
                      <i class="fas fa-route text-white text-sm"></i>
                    </div>
                    <span :class="getRouteHosts(row.route) === '*' ? 'text-slate-400' : 'text-teal-600 font-medium'" class="item-title" :title="getRouteHosts(row.route)">{{ getRouteHosts(row.route) }}</span>
                  </div>
                </td>
                <td class="td-text"><span class="font-mono">{{ row.route.index + 1 }}</span></td>
                <td class="td-text"><span class="font-mono">{{ row.route.serverName }}</span></td>
                <td class="px-4 py-3"><code class="text-xs font-mono text-slate-700 break-all">{{ getRoutePaths(row.route) }}</code></td>
                <td class="px-4 py-3"><span class="text-xs text-slate-600">{{ getRouteMethods(row.route) }}</span></td>
                <td class="px-4 py-3"><span :class="getHandlerTagClass(row.route)" class="inline-block text-xs px-2 py-0.5 rounded-lg">{{ getHandlerKindLabel(getTerminalHandler(row.route)?.handler as string) }}</span></td>
                <td class="px-4 py-3"><code class="text-xs font-mono text-slate-700 break-all">{{ getHandlerSummary(row.route) }}</code></td>
                <td class="px-4 py-3">
                  <div class="table-actions">
                    <template v-if="viewMode === 'order' && portal.hasPerm('PUT /api/caddy/route/:index/position')">
                      <button class="btn-icon btn-icon-slate" :disabled="!canMove(row.route, -1)" :aria-busy="isMovingRoute(row.route, -1)" :title="$t('上移')" :aria-label="$t('上移')" @click="moveRoute(row.route, -1)"><i class="fas text-xs" :class="isMovingRoute(row.route, -1) ? 'fa-spinner fa-spin' : 'fa-arrow-up'" aria-hidden="true"></i></button>
                      <button class="btn-icon btn-icon-slate" :disabled="!canMove(row.route, 1)" :aria-busy="isMovingRoute(row.route, 1)" :title="$t('下移')" :aria-label="$t('下移')" @click="moveRoute(row.route, 1)"><i class="fas text-xs" :class="isMovingRoute(row.route, 1) ? 'fa-spinner fa-spin' : 'fa-arrow-down'" aria-hidden="true"></i></button>
                    </template>
                    <button v-if="portal.hasPerm('PUT /api/caddy/route/:index')" class="btn-icon btn-icon-indigo" :disabled="moving" :title="$t('编辑')" :aria-label="$t('编辑')" @click="editModalRef?.show(row.route, row.route.serverName, snapshots[row.route.serverName]?.revision)"><i class="fas fa-pen text-xs"></i></button>
                    <button v-if="portal.hasPerm('DELETE /api/caddy/route/:index')" class="btn-icon btn-icon-red" :disabled="moving" :title="$t('删除')" :aria-label="$t('删除')" @click="deleteRoute(row.route)"><i class="fas fa-trash text-xs"></i></button>
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>

      <!-- 移动端卡片 -->
      <div class="card-list-mobile">
        <template v-for="row in routeListRows" :key="row.key">
          <button v-if="row.type === 'host'" type="button" class="flex w-full items-center gap-2 border-y border-slate-100 bg-slate-50 px-3 py-2 text-left" :aria-expanded="!collapsedHosts.includes(row.host)" @click="toggleHost(row.host)">
            <i class="fas fa-chevron-right text-slate-400 text-xs transition-transform" :class="{ 'rotate-90': !collapsedHosts.includes(row.host) }"></i>
            <i class="fas fa-globe text-teal-500 text-xs"></i>
            <span class="text-xs text-slate-400">Host</span>
            <span :class="row.host === '*' ? 'text-slate-400' : 'text-teal-600 font-medium'" class="text-sm truncate">{{ row.host }}</span>
            <span class="ml-auto text-xs text-slate-400 whitespace-nowrap">{{ $t('共') }} <span class="font-medium text-slate-600">{{ row.count }}</span> {{ $t('条') }}</span>
          </button>
          <div v-else v-show="!row.grouped || !collapsedHosts.includes(row.host)" class="card-interactive">
            <div class="card-info-row">
              <div class="list-icon bg-indigo-400">
                <i class="fas fa-route text-white text-base"></i>
              </div>
              <div class="min-w-0">
                <span class="item-title-sm">{{ getRouteHosts(row.route) }}</span>
                <span class="item-subtitle">{{ getHandlerKindLabel(getTerminalHandler(row.route)?.handler as string) }}</span>
              </div>
            </div>

            <div class="card-prop-row-start">
              <span class="prop-label-start">{{ $t('服务') }}</span>
              <code class="text-xs font-mono text-slate-700 break-all">{{ row.route.serverName }}</code>
            </div>
            <div class="card-prop-row">
              <span class="prop-label">{{ $t('执行顺序') }}</span>
              <span class="text-xs text-slate-500">{{ row.route.index + 1 }}</span>
            </div>
            <div class="card-prop-row-start">
              <span class="prop-label-start">Path</span>
              <code class="text-xs font-mono text-slate-700 break-all">{{ getRoutePaths(row.route) }}</code>
            </div>
            <div class="card-prop-row">
              <span class="prop-label">Method</span>
              <span class="text-xs text-slate-500">{{ getRouteMethods(row.route) }}</span>
            </div>
            <div class="card-prop-row-start">
              <span class="prop-label-start">{{ $t('后端') }}</span>
              <code :class="getHandlerTagClass(row.route)" class="code-chip">{{ getHandlerSummary(row.route) }}</code>
            </div>

            <div class="card-actions">
              <template v-if="viewMode === 'order' && portal.hasPerm('PUT /api/caddy/route/:index/position')">
                <button class="btn-icon btn-icon-slate" :disabled="!canMove(row.route, -1)" :aria-busy="isMovingRoute(row.route, -1)" :title="$t('上移')" @click="moveRoute(row.route, -1)"><i class="fas text-xs" :class="isMovingRoute(row.route, -1) ? 'fa-spinner fa-spin' : 'fa-arrow-up'" aria-hidden="true"></i><span class="text-xs ml-1">{{ $t('上移') }}</span></button>
                <button class="btn-icon btn-icon-slate" :disabled="!canMove(row.route, 1)" :aria-busy="isMovingRoute(row.route, 1)" :title="$t('下移')" @click="moveRoute(row.route, 1)"><i class="fas text-xs" :class="isMovingRoute(row.route, 1) ? 'fa-spinner fa-spin' : 'fa-arrow-down'" aria-hidden="true"></i><span class="text-xs ml-1">{{ $t('下移') }}</span></button>
              </template>
              <button v-if="portal.hasPerm('PUT /api/caddy/route/:index')" class="btn-icon btn-icon-indigo" :disabled="moving" :title="$t('编辑')" @click="editModalRef?.show(row.route, row.route.serverName, snapshots[row.route.serverName]?.revision)">
                <i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span>
              </button>
              <button v-if="portal.hasPerm('DELETE /api/caddy/route/:index')" class="btn-icon btn-icon-red" :disabled="moving" :title="$t('删除')" @click="deleteRoute(row.route)">
                <i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span>
              </button>
            </div>
          </div>
        </template>
      </div>
    </template>
  </div>

  <RouteEditModal ref="editModalRef" :servers="routeServerOptions" @success="loadRoutes" />
</template>
