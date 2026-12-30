<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { CronJob, CronTypeInfo } from '@/service/types'

import { formatTime as formatLocalTime } from '@/helper/format'

import PageSearch from '@/component/page-search.vue'

import JobEditModal from './widget/job-edit-modal.vue'
import JobLogsModal from './widget/job-logs-modal.vue'

@Component({
    components: { PageSearch, JobEditModal, JobLogsModal }
})
class CronJobs extends Vue {
    portal = usePortal()

    @Ref readonly editModalRef!: InstanceType<typeof JobEditModal>
    @Ref readonly logsModalRef!: InstanceType<typeof JobLogsModal>

    jobs: CronJob[] = []
    loading = false
    runningJobs = new Set<string>()
    togglingJobs = new Set<string>()
    searchText = ''
    types: CronTypeInfo[] = []

    get dockerAvailable() {
        return this.portal.serviceAvailability.docker
    }

    get filteredJobs() {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.jobs
        }
        return this.jobs.filter(j =>
            j.name.toLowerCase().includes(keyword) ||
            j.id.toLowerCase().includes(keyword) ||
            j.schedule.toLowerCase().includes(keyword) ||
            j.type.toLowerCase().includes(keyword) ||
            j.description.toLowerCase().includes(keyword) ||
            j.content.toLowerCase().includes(keyword) ||
            (j.workDir || '').toLowerCase().includes(keyword)
        )
    }

    formatTime = formatLocalTime

    runtimeStatusText(job: CronJob): string {
        if (job.runtimeStatus === 'scheduled') {
            return this.$t('调度中')
        }
        if (job.runtimeStatus === 'unregistered') {
            return this.$t('未注册')
        }
        return this.$t('已禁用')
    }

    runtimeStatusClass(job: CronJob): string {
        if (job.runtimeStatus === 'scheduled') {
            return 'text-emerald-600 font-medium'
        }
        if (job.runtimeStatus === 'unregistered') {
            return 'text-amber-600 font-medium'
        }
        return 'text-slate-500'
    }

    isDockerJob(job: CronJob): boolean {
        return job.type === 'DOCKER_TMP' || job.type === 'DOCKER_CTR'
    }

    canOperateJob(job: CronJob): boolean {
        return !this.isDockerJob(job) || this.dockerAvailable
    }

    async loadTypes() {
        try {
            const res = await api.cronTypeList()
            const types = res.payload?.types || []
            this.types = this.dockerAvailable
                ? types
                : types.filter(type => type.value !== 'DOCKER_TMP' && type.value !== 'DOCKER_CTR')
        } catch {
            this.types = []
        }
    }

    async loadJobs() {
        this.loading = true
        try {
            const res = await api.cronJobList()
            this.jobs = res.payload?.jobs || []
        } finally {
            this.loading = false
        }
    }

    openCreateModal() {
        if (this.types.length === 0) {
            this.portal.showNotification('error', this.$t('暂无可用脚本类型'))
            return
        }
        this.editModalRef?.show(null, this.types)
    }

    openEditModal(job: CronJob) {
        this.editModalRef?.show(job, this.types)
    }

    openDelete(job: CronJob) {
        this.portal.showConfirm({
            title: this.$t('删除计划任务'),
            message: this.$t('确定要删除任务 <strong class="text-slate-900">{0}</strong> 吗？此操作不可恢复。', job.name),
            icon: 'fa-trash',
            iconColor: 'red',
            confirmText: this.$t('确认删除'),
            danger: true,
            onConfirm: async () => {
                await api.cronJobDelete(job.id)
                this.portal.showNotification('success', this.$t('任务已删除'))
                this.loadJobs()
            }
        })
    }

    async toggleEnabled(job: CronJob) {
        if (this.togglingJobs.has(job.id)) {
            return
        }
        this.togglingJobs.add(job.id)
        const enabled = !job.enabled
        try {
            await api.cronJobStatusPatch(job.id, enabled)
            this.portal.showNotification('success', enabled ? this.$t('任务已启用') : this.$t('任务已禁用'))
            await this.loadJobs()
        } finally {
            this.togglingJobs.delete(job.id)
        }
    }

    async runNow(job: CronJob) {
        if (this.runningJobs.has(job.id)) {
            return
        }
        this.runningJobs.add(job.id)
        try {
            await api.cronJobRun(job.id)
            this.portal.showNotification('success', this.$t('任务 "{0}" 已触发', job.name))
        } finally {
            this.runningJobs.delete(job.id)
        }
    }

    openLogs(job: CronJob) {
        this.logsModalRef?.show(job)
    }

    mounted() {
        this.loadTypes()
        this.loadJobs()
    }
}

export default toNative(CronJobs)
</script>

<template>
  <div class="page">
    <div class="page-toolbar">
      <div class="toolbar-desktop">
        <div class="flex items-center gap-3">
          <div class="page-icon bg-amber-500">
            <i class="fas fa-clock text-white"></i>
          </div>
          <div>
            <h1 class="title-text">{{ $t('计划任务') }}</h1>
            <p class="title-subtitle">{{ $t('按设定时间或周期自动执行脚本命令') }}</p>
          </div>
        </div>
        <div class="action-group">
          <PageSearch v-model="searchText" search-key="cron-jobs" :placeholder="$t('搜索任务名称或执行计划...')" focus-color="amber" type-to-search />
          <button class="btn btn-secondary" @click="loadJobs()">
            <i class="fas fa-rotate"></i>{{ $t('刷新') }}
          </button>
          <button v-if="portal.hasPerm('POST /api/cron/jobs')" class="btn btn-amber" @click="openCreateModal()">
            <i class="fas fa-plus"></i>{{ $t('新建任务') }}
          </button>
        </div>
      </div>

      <div class="block md:hidden">
        <div class="flex items-center justify-between">
          <div class="title-group flex-1">
            <div class="page-icon bg-amber-500">
              <i class="fas fa-clock text-white"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ $t('计划任务') }}</h1>
              <p class="title-subtitle-truncate">{{ $t('定时自动执行脚本') }}</p>
            </div>
          </div>
          <div class="action-group-sm">
            <button class="btn btn-secondary btn-square" :title="$t('刷新')" @click="loadJobs()">
              <i class="fas fa-rotate text-sm"></i>
            </button>
            <button v-if="portal.hasPerm('POST /api/cron/jobs')" class="btn btn-amber btn-square" :title="$t('新建任务')" @click="openCreateModal()">
              <i class="fas fa-plus text-sm"></i>
            </button>
          </div>
        </div>
      </div>
    </div>
    <div class="mobile-search">
      <PageSearch v-model="searchText" search-key="cron-jobs" :placeholder="$t('搜索任务名称或执行计划...')" width-class="w-full" focus-color="amber" />
    </div>

    <div v-if="loading" class="card-body">
      <div class="empty-state">
        <div class="spinner-lg"></div>
        <p class="text-slate-500">{{ $t('加载中...') }}</p>
      </div>
    </div>

    <div v-else-if="filteredJobs.length === 0" class="card-body">
      <div class="empty-state">
        <div class="empty-state-icon">
          <i class="fas fa-clock text-4xl text-slate-300"></i>
        </div>
        <p class="empty-state-title">{{ jobs.length === 0 ? $t('暂无计划任务') : $t('未找到匹配任务') }}</p>
        <p class="empty-state-description">{{ jobs.length === 0 ? $t('点击「新建任务」创建第一个定时任务') : $t('尝试更换关键词或清空搜索条件') }}</p>
      </div>
    </div>

    <template v-else>
      <div class="card-table card-table-desktop">
        <table class="data-table">
          <thead>
            <tr class="data-table-heading">
              <th class="th">{{ $t('任务名称') }}</th>
              <th class="w-36 th">{{ $t('执行计划') }}</th>
              <th class="w-20 th">{{ $t('类型') }}</th>
              <th class="w-28 th">{{ $t('状态') }}</th>
              <th class="w-36 th">{{ $t('下次执行') }}</th>
              <th class="w-36 th">{{ $t('上次执行') }}</th>
              <th class="w-36 th-right">{{ $t('操作') }}</th>
            </tr>
          </thead>
          <tbody class="data-table-body">
            <tr v-for="job in filteredJobs" :key="job.id" class="data-table-row">
              <td class="td-resource">
                <div class="inline-info">
                  <div class="row-icon bg-violet-400">
                    <i class="fas fa-clock text-white text-sm"></i>
                  </div>
                  <div class="min-w-0">
                    <span class="item-title">{{ job.name }}</span>
                    <span v-if="job.description" class="item-subtitle">{{ job.description }}</span>
                  </div>
                </div>
              </td>
              <td class="px-4 py-3">
                <code class="text-xs text-slate-700 font-mono bg-slate-100 px-1.5 py-0.5 rounded">{{ job.schedule }}</code>
              </td>
              <td class="px-4 py-3">
                <span class="badge-sm font-mono bg-slate-100 text-slate-700">{{ job.type }}</span>
              </td>
              <td class="px-4 py-3 whitespace-nowrap">
                <span class="text-xs" :class="runtimeStatusClass(job)">{{ runtimeStatusText(job) }}</span>
              </td>
              <td class="px-4 py-3 text-xs text-slate-600 whitespace-nowrap">{{ formatTime(job.nextRun) }}</td>
              <td class="px-4 py-3 text-xs text-slate-600 whitespace-nowrap">{{ formatTime(job.lastRun) }}</td>
              <td class="px-4 py-3">
                <div class="table-actions">
                  <button v-if="portal.hasPerm('PATCH /api/cron/jobs/:id') && (canOperateJob(job) || job.enabled)" type="button" class="btn-icon" :class="job.enabled ? 'btn-icon-amber' : 'btn-icon-emerald'" :title="job.enabled ? $t('禁用') : $t('启用')" :aria-label="job.enabled ? $t('禁用') : $t('启用')" :disabled="togglingJobs.has(job.id)" :aria-busy="togglingJobs.has(job.id)" @click="toggleEnabled(job)">
                    <i class="fas text-xs" :class="togglingJobs.has(job.id) ? 'fa-spinner fa-spin' : (job.enabled ? 'fa-toggle-off' : 'fa-toggle-on')" aria-hidden="true"></i>
                  </button>
                  <button v-if="portal.hasPerm('POST /api/cron/jobs/:id/run') && canOperateJob(job)" class="btn-icon btn-icon-emerald" :title="$t('立即执行')" :aria-label="$t('立即执行')" :disabled="runningJobs.has(job.id)" :aria-busy="runningJobs.has(job.id)" @click="runNow(job)">
                    <i :class="runningJobs.has(job.id) ? 'fas fa-spinner fa-spin text-xs' : 'fas fa-play text-xs'"></i>
                  </button>
                  <button v-if="portal.hasPerm('GET /api/cron/jobs/:id/logs')" class="btn-icon btn-icon-slate" :title="$t('执行日志')" :aria-label="$t('执行日志')" @click="openLogs(job)">
                    <i class="fas fa-file-lines text-xs" aria-hidden="true"></i>
                  </button>
                  <button v-if="portal.hasPerm('PUT /api/cron/jobs/:id') && canOperateJob(job)" class="btn-icon btn-icon-blue" :title="$t('编辑')" :aria-label="$t('编辑')" @click="openEditModal(job)">
                    <i class="fas fa-pen text-xs"></i>
                  </button>
                  <button v-if="portal.hasPerm('DELETE /api/cron/jobs/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" :aria-label="$t('删除')" @click="openDelete(job)">
                    <i class="fas fa-trash text-xs"></i>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <!-- 移动端卡片列表 -->
      <div class="card-list-mobile">
        <div v-for="job in filteredJobs" :key="job.id" class="card-interactive">
          <div class="flex items-start justify-between gap-3 mb-3">
            <div class="inline-info flex-1">
              <div class="list-icon bg-violet-400">
                <i class="fas fa-clock text-white text-base"></i>
              </div>
              <div class="min-w-0">
                <span class="item-title-sm">{{ job.name }}</span>
                <span class="item-subtitle-mono">{{ job.id }}</span>
              </div>
            </div>
            <span class="text-xs flex-shrink-0" :class="runtimeStatusClass(job)">{{ runtimeStatusText(job) }}</span>
          </div>

          <div class="text-xs">
            <div class="card-prop-row-start">
              <span class="w-20 flex-shrink-0 text-slate-400">{{ $t('执行计划') }}</span>
              <code class="min-w-0 text-slate-700 font-mono truncate">{{ job.schedule }}</code>
            </div>
            <div class="card-prop-row-start">
              <span class="w-20 flex-shrink-0 text-slate-400">{{ $t('类型') }}</span>
              <span class="min-w-0 text-slate-600 font-mono truncate">{{ job.type }}</span>
            </div>
            <div class="card-prop-row-start">
              <span class="w-20 flex-shrink-0 text-slate-400">{{ $t('下次执行') }}</span>
              <span class="min-w-0 text-slate-600 truncate">{{ formatTime(job.nextRun) }}</span>
            </div>
            <div class="card-prop-row-start">
              <span class="w-20 flex-shrink-0 text-slate-400">{{ $t('上次执行') }}</span>
              <span class="min-w-0 text-slate-600 truncate">{{ formatTime(job.lastRun) }}</span>
            </div>
            <div v-if="job.description" class="card-prop-row-start">
              <span class="w-20 flex-shrink-0 text-slate-400">{{ $t('描述') }}</span>
              <span class="min-w-0 text-slate-600 break-words">{{ job.description }}</span>
            </div>
          </div>

          <div class="card-actions justify-end mt-3">
            <button v-if="portal.hasPerm('PATCH /api/cron/jobs/:id') && (canOperateJob(job) || job.enabled)" type="button" class="btn-icon" :class="job.enabled ? 'btn-icon-amber' : 'btn-icon-emerald'" :title="job.enabled ? $t('禁用') : $t('启用')" :aria-label="job.enabled ? $t('禁用') : $t('启用')" :disabled="togglingJobs.has(job.id)" :aria-busy="togglingJobs.has(job.id)" @click="toggleEnabled(job)">
              <i class="fas text-xs" :class="togglingJobs.has(job.id) ? 'fa-spinner fa-spin' : (job.enabled ? 'fa-toggle-off' : 'fa-toggle-on')" aria-hidden="true"></i>
            </button>
            <button v-if="portal.hasPerm('POST /api/cron/jobs/:id/run') && canOperateJob(job)" class="btn-icon btn-icon-emerald" :title="$t('立即执行')" :aria-label="$t('立即执行')" :disabled="runningJobs.has(job.id)" :aria-busy="runningJobs.has(job.id)" @click="runNow(job)"><i :class="runningJobs.has(job.id) ? 'fas fa-spinner fa-spin text-xs' : 'fas fa-play text-xs'"></i></button>
            <button v-if="portal.hasPerm('GET /api/cron/jobs/:id/logs')" class="btn-icon btn-icon-slate" :title="$t('执行日志')" :aria-label="$t('执行日志')" @click="openLogs(job)"><i class="fas fa-file-lines text-xs" aria-hidden="true"></i></button>
            <button v-if="portal.hasPerm('PUT /api/cron/jobs/:id') && canOperateJob(job)" class="btn-icon btn-icon-blue" :title="$t('编辑')" :aria-label="$t('编辑')" @click="openEditModal(job)"><i class="fas fa-pen text-xs"></i></button>
            <button v-if="portal.hasPerm('DELETE /api/cron/jobs/:id')" class="btn-icon btn-icon-red" :title="$t('删除')" :aria-label="$t('删除')" @click="openDelete(job)"><i class="fas fa-trash text-xs"></i></button>
          </div>
        </div>
      </div>
    </template>
  </div>

  <JobEditModal ref="editModalRef" @success="loadJobs()" />
  <JobLogsModal ref="logsModalRef" />
</template>
