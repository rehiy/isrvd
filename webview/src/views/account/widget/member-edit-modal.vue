<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { RouteAccessPerm } from '@/service/types'
import type { MemberInfo, MemberUpsert, Route } from '@/service/types'

import BaseModal from '@/component/modal.vue'

// 方法颜色映射
const METHOD_COLOR: Record<string, string> = {
    GET:    'bg-blue-50 text-blue-600',
    POST:   'bg-green-50 text-green-700',
    PUT:    'bg-yellow-50 text-yellow-700',
    PATCH:  'bg-orange-50 text-orange-700',
    DELETE: 'bg-red-50 text-red-600',
    ANY:    'bg-purple-50 text-purple-700',
}

// 模块元信息（图标 + 显示名）
const MODULE_META: Record<string, { icon: string; label: string }> = {
    overview: { icon: 'fas fa-gauge-high',  label: '系统概览' },
    system:   { icon: 'fas fa-gear',        label: '系统管理' },
    account:  { icon: 'fas fa-users',       label: '用户管理' },
    node:     { icon: 'fas fa-server',      label: '集中管控' },
    shell:    { icon: 'fas fa-terminal',    label: 'Shell 终端' },
    filer:    { icon: 'fas fa-folder',      label: '文件管理' },
    copilot:  { icon: 'fas fa-robot',       label: 'AI 助手' },
    apisix:   { icon: 'fas fa-route',       label: 'APISIX' },
    caddy:    { icon: 'fas fa-shield',      label: 'Caddy 网关' },
    metrics:  { icon: 'fas fa-chart-line',  label: '监控指标' },
    monitor:  { icon: 'fas fa-wave-square', label: '系统监控' },
    docker:   { icon: 'fab fa-docker',      label: 'Docker' },
    swarm:    { icon: 'fas fa-layer-group', label: 'Swarm' },
    compose:  { icon: 'fas fa-cubes',       label: 'Compose' },
    cron:     { icon: 'fas fa-clock',       label: '计划任务' },
}

interface RouteGroup {
    module: string
    label: string
    icon: string
    routes: Route[]
}

@Component({
    expose: ['show'],
    components: { BaseModal },
    emits: ['success']
})
class MemberEditModal extends Vue {
    portal = usePortal()
    // ─── 数据属性 ───
    @Setup(useId) readonly formId!: string

    isOpen = false
    modalLoading = false
    routesLoading = false
    routeGroups: RouteGroup[] = []
    // 非具体权限路由 key 集合（匿名/登录即可），默认勾选且不可取消
    autoPerms: Set<string> = new Set()
    // formData.permissions 的 Set 镜像，用于 O(1) 查找
    permSet: Set<string> = new Set()
    methodColor = METHOD_COLOR
    // 编辑时保存原始用户名，用于后端定位
    originalUsername = ''
    formData: MemberUpsert = {
        username: '',
        password: '',
        homeDirectory: '',
        description: '',
        permissions: []
    }

    // ─── 计算属性 ───
    // 是否为编辑模式
    get isEdit() {
        return this.originalUsername !== ''
    }

    // 弹窗标题
    get title() {
        return this.isEdit ? this.$t('编辑成员') : this.$t('新建成员')
    }

    // 全部可授权的接口
    get routes() {
        return this.routeGroups.flatMap(group => group.routes)
    }

    // ─── 方法 ───
    // 加载权限路由并按模块分组，无需授权的路由自动勾选且不可取消。
    async loadRoutes() {
        if (this.routeGroups.length > 0) {
            return
        }
        this.routesLoading = true
        try {
            const res = await api.accountRouteList()
            const items: Route[] = res.payload || []
            // 收集非具体权限路由（匿名/登录即可），自动勾选且不可取消
            const autoPerms = new Set<string>()
            for (const item of items) {
                if (item.access !== RouteAccessPerm) {
                    autoPerms.add(item.key)
                }
            }
            this.autoPerms = autoPerms
            // 按 module 分组，保持模块顺序
            const moduleOrder = Object.keys(MODULE_META)
            const groupMap = new Map<string, Route[]>()
            for (const item of items) {
                if (!groupMap.has(item.module)) {
                    groupMap.set(item.module, [])
                }
                groupMap.get(item.module)?.push(item)
            }
            // 按预定义顺序排列模块，未知模块追加到末尾
            const ordered: RouteGroup[] = []
            for (const mod of moduleOrder) {
                if (groupMap.has(mod)) {
                    const meta = MODULE_META[mod] || { icon: 'fas fa-circle', label: mod }
                    ordered.push({ module: mod, label: meta.label, icon: meta.icon, routes: groupMap.get(mod) ?? [] })
                    groupMap.delete(mod)
                }
            }
            for (const [mod, routes] of groupMap) {
                const meta = MODULE_META[mod] || { icon: 'fas fa-circle', label: mod }
                ordered.push({ module: mod, label: meta.label, icon: meta.icon, routes })
            }
            this.routeGroups = ordered
        } finally {
            this.routesLoading = false
        }
    }

    // 打开成员弹窗，未传成员时为新建。
    async show(member: MemberInfo | null = null) {
        if (member) {
            this.originalUsername = member.username
            const perms = [...(member.permissions || [])]
            this.formData = {
                username: member.username,
                password: '',
                homeDirectory: member.homeDirectory,
                description: member.description,
                permissions: perms
            }
            this.permSet = new Set(perms)
        } else {
            this.originalUsername = ''
            this.formData = {
                username: '', password: '', homeDirectory: '', description: '',
                permissions: []
            }
            this.permSet = new Set()
        }
        this.isOpen = true
        await this.loadRoutes()
    }

    // 路由是否被勾选（自动权限路由始终返回 true）
    isChecked(key: string): boolean {
        return this.autoPerms.has(key) || this.permSet.has(key)
    }

    // 路由是否为自动勾选（不可手动取消）
    isAuto(key: string): boolean {
        return this.autoPerms.has(key)
    }

    // 切换单个接口权限，自动授予的权限不可取消
    togglePerm(key: string) {
        if (this.autoPerms.has(key)) {
            return
        }
        if (this.permSet.has(key)) {
            this.permSet.delete(key)
            this.formData.permissions = this.formData.permissions.filter(k => k !== key)
        } else {
            this.permSet.add(key)
            this.formData.permissions = [...this.formData.permissions, key]
        }
    }

    // 可批量授权的接口，排除需要单独授予的
    bulkRouteKeys(routes: Route[]) {
        return routes.filter(route => route.access === RouteAccessPerm && !route.explicitGrant).map(route => route.key)
    }

    // 用快捷选择替换当前权限，可保留单独授予的权限
    applyRouteShortcut(keys: string[], preserveExplicit = false) {
        const replaced = preserveExplicit
            ? this.bulkRouteKeys(this.routes)
            : this.routes.filter(route => route.access === RouteAccessPerm).map(route => route.key)
        const replacedKeys = new Set(replaced)
        const preserved = this.formData.permissions.filter(key => !replacedKeys.has(key))
        this.formData.permissions = [...preserved, ...keys]
        this.permSet = new Set(this.formData.permissions)
    }

    // 只选择查询接口
    selectReadOnlyRoutes() {
        this.applyRouteShortcut(this.bulkRouteKeys(this.routes).filter(key => this.methodOf(key) === 'GET'))
    }

    // 分组内是否全部选中
    isGroupAllChecked(routes: Route[]): boolean {
        const keys = this.bulkRouteKeys(routes)
        return keys.length > 0 && keys.every(key => this.permSet.has(key))
    }

    // 分组内是否部分选中
    isGroupPartialChecked(routes: Route[]): boolean {
        const keys = this.bulkRouteKeys(routes)
        const checked = keys.filter(key => this.permSet.has(key)).length
        return checked > 0 && checked < keys.length
    }

    // 全选或取消整个分组
    toggleGroup(routes: Route[]) {
        const keys = this.bulkRouteKeys(routes)
        if (keys.every(key => this.permSet.has(key))) {
            keys.forEach(key => this.permSet.delete(key))
        } else {
            keys.forEach(key => this.permSet.add(key))
        }
        this.formData.permissions = [...this.permSet]
    }

    // 权限标识中的请求方法
    methodOf(key: string): string {
        return key.split(' ')[0]
    }

    // 权限标识中的接口路径
    pathOf(key: string): string {
        return key.split(' ')[1]
    }

    // 创建或更新成员，新建时必须填写密码。
    async handleConfirm() {
        if (this.modalLoading || !this.formData.username?.trim()) {
            return
        }
        if (!this.isEdit && !this.formData.password?.trim()) {
            this.portal.showNotification('warning', this.$t('请填写登录密码'))
            return
        }
        this.modalLoading = true
        try {
            if (this.isEdit) {
                await api.accountMemberUpdate(this.originalUsername, this.formData)
                this.portal.showNotification('success', this.$t('成员更新成功'))
            } else {
                await api.accountMemberCreate(this.formData)
                this.portal.showNotification('success', this.$t('成员添加成功'))
            }
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(MemberEditModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="title" :loading="modalLoading" :confirm-form="formId" confirm-class="btn-blue">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label class="block">
          <span class="form-label">{{ $t('用户名') }} <span class="text-red-500">*</span></span>
          <input v-model="formData.username" type="text" :placeholder="$t('请输入用户名')" required :disabled="isEdit" class="input disabled:bg-slate-50 disabled:text-slate-500" autocomplete="off" />
        </label>
        <p v-if="isEdit" class="form-help">{{ $t('用户名不可修改') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">
            {{ $t('密码') }}
            <span v-if="!isEdit" class="text-red-500">*</span>
          </span>
          <input v-model="formData.password" type="password" :placeholder="isEdit ? $t('留空则保持不变') : $t('请输入登录密码')" class="input" autocomplete="new-password" />
        </label>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('家目录') }}</span>
          <input v-model="formData.homeDirectory" type="text" class="input" />
        </label>
        <p class="form-help">{{ $t('可选，相对路径基于"基础目录"，留空则自动创建为 基础目录/用户名') }}</p>
      </div>
      <div>
        <label class="block">
          <span class="form-label">{{ $t('描述') }}</span>
          <input v-model="formData.description" type="text" class="input" maxlength="64" />
        </label>
        <p class="form-help">{{ $t('可选，用于标识成员用途，最长 64 字符') }}</p>
      </div>
      <!-- 路由权限 -->
      <div>
        <div class="flex items-center gap-2 mb-2">
          <label class="form-label">{{ $t('路由权限') }}</label>
          <div class="action-group-sm ml-auto">
            <button type="button" class="btn btn-secondary btn-sm" @click="applyRouteShortcut(bulkRouteKeys(routes), true)">{{ $t('全选') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" @click="selectReadOnlyRoutes">{{ $t('只读') }}</button>
            <button type="button" class="btn btn-ghost btn-sm" @click="applyRouteShortcut([])">{{ $t('清空') }}</button>
          </div>
        </div>
        <div class="space-y-2">
          <div v-for="group in routeGroups" :key="group.module" class="rounded-lg border border-slate-200 overflow-hidden">
            <!-- 模块标题行（全选/取消） -->
            <label
              class="check-label w-full px-3 py-2 bg-slate-100 border-b border-slate-200 transition-colors"
              :class="bulkRouteKeys(group.routes).length ? 'hover:bg-slate-200' : 'cursor-not-allowed'"
            >
              <input
                type="checkbox"
                :checked="isGroupAllChecked(group.routes)"
                :indeterminate="isGroupPartialChecked(group.routes)"
                :disabled="!bulkRouteKeys(group.routes).length"
                :aria-label="$t(group.label)"
                class="w-4 h-4 accent-blue-500 focus:ring-blue-500 shrink-0"
                @change="toggleGroup(group.routes)"
              />
              <i :class="[group.icon, 'text-slate-400 w-4 text-center text-xs']" aria-hidden="true"></i>
              <span class="text-xs font-semibold text-slate-700">{{ $t(group.label) }}</span>
              <span class="ml-auto text-xs text-slate-400">
                {{ group.routes.filter(r => isChecked(r.key)).length }} / {{ group.routes.length }}
              </span>
            </label>
            <!-- 路由列表 -->
            <div class="divide-y divide-slate-100">
              <label
                v-for="item in group.routes"
                :key="item.key"
                class="check-label w-full px-3 py-1.5"
                :class="isAuto(item.key) ? 'opacity-60 cursor-not-allowed' : 'hover:bg-slate-50'"
              >
                <input type="checkbox" :checked="isChecked(item.key)" :disabled="isAuto(item.key)" class="w-4 h-4 accent-blue-500 focus:ring-blue-500 shrink-0" @change="togglePerm(item.key)" />
                <span :class="['inline-block w-14 text-center text-xs font-mono font-semibold rounded px-1 py-0.5 flex-shrink-0', methodColor[methodOf(item.key)] || 'bg-slate-100 text-slate-600']">
                  {{ methodOf(item.key) }}
                </span>
                <span class="inline-info flex-1">
                  <span class="text-xs text-slate-700 truncate">{{ $t(item.label || item.key) }}</span>
                  <code class="hidden sm:inline text-xs text-slate-400 font-mono truncate">{{ pathOf(item.key) }}</code>
                </span>
                <span v-if="isAuto(item.key)" class="ml-auto text-xs text-slate-400 flex-shrink-0">{{ $t('自动') }}</span>
                <span v-else-if="item.explicitGrant" class="badge-xs badge-warning shrink-0">{{ $t('需单独勾选') }}</span>
              </label>
            </div>
          </div>
        </div>
      </div>
    </form>

    <template #confirm-text>{{ isEdit ? $t('保存') : $t('新建') }}</template>
  </BaseModal>
</template>
