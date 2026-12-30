<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import api from '@/service/api'
import type { CronJob, CronJobLog } from '@/service/types'

import { formatTime as formatLocalTime } from '@/helper/format'

import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal }
})
class JobLogsModal extends Vue {
    isOpen = false
    job: CronJob | null = null
    logs: CronJobLog[] = []
    private request: AbortController | null = null

    get loading() {
        return this.request !== null
    }

    get successCount() {
        return this.logs.filter(item => item.success).length
    }

    get failedCount() {
        return this.logs.length - this.successCount
    }

    async show(job: CronJob) {
        this.cancelLoad()
        this.job = job
        this.logs = []
        this.isOpen = true
        await this.loadLogs()
    }

    async loadLogs() {
        if (!this.job || this.loading) {
            return
        }
        const controller = new AbortController()
        this.request = controller
        try {
            const res = await api.cronJobLogs(this.job.id, 50, controller.signal)
            if (!controller.signal.aborted) {
                this.logs = res.payload?.logs || []
            }
        } catch (error) {
            if (!controller.signal.aborted) {
                throw error
            }
        } finally {
            if (this.request === controller) {
                this.request = null
            }
        }
    }

    cancelLoad() {
        this.request?.abort()
        this.request = null
    }

    beforeUnmount() {
        this.cancelLoad()
    }

    formatTime = formatLocalTime

    formatDuration(ms: number): string {
        return ms < 1000 ? `${ms}ms` : `${(ms / 1000).toFixed(2)}s`
    }
}

export default toNative(JobLogsModal)
</script>

<template>
  <BaseModal
    v-model="isOpen" :title="$t('执行日志')" :subtitle="job?.name" :show-confirm="false"
    show-refresh :refresh-loading="loading" @refresh="loadLogs" @cancel="cancelLoad"
  >
    <div v-if="loading" class="empty-state">
      <div class="spinner-lg"></div>
      <p class="text-sm text-slate-500">{{ $t('加载中...') }}</p>
    </div>

    <div v-else>
      <div class="detail-value mb-4">
        <div class="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-slate-500">
          <span>{{ $t('执行计划') }} <code class="font-mono">{{ job?.schedule }}</code></span>
          <span>{{ job?.type }}</span>
          <span>{{ $t('最近') }} {{ logs.length }} {{ $t('次') }}</span>
          <span class="text-emerald-600">{{ $t('成功') }} {{ successCount }}</span>
          <span class="text-red-600">{{ $t('失败') }} {{ failedCount }}</span>
        </div>
      </div>

      <div v-if="logs.length === 0" class="empty-state">
        <div class="empty-state-icon bg-white!">
          <i class="fas fa-file-lines text-2xl text-slate-300"></i>
        </div>
        <p class="text-slate-500 text-sm">{{ $t('暂无执行记录') }}</p>
      </div>

      <div v-else class="divide-y divide-slate-200">
        <div v-for="(log, idx) in logs" :key="log.runId || idx" class="py-3 first:pt-0 last:pb-0">
          <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-2 mb-2">
            <span class="badge-sm gap-1.5 w-fit" :class="log.success ? 'bg-emerald-50 text-emerald-600' : 'bg-red-50 text-red-600'">
              <i :class="log.success ? 'fas fa-circle-check' : 'fas fa-circle-xmark'"></i>
              {{ log.success ? $t('成功') : $t('失败') }}
            </span>
            <div class="flex items-center gap-3 text-xs text-slate-400">
              <span><i class="far fa-clock mr-1"></i>{{ formatDuration(log.duration) }}</span>
              <span>{{ formatTime(log.startTime) }}</span>
            </div>
          </div>

          <pre v-if="log.output" class="terminal-surface log-output rounded-lg overflow-auto max-h-48">{{ log.output }}</pre>
          <pre v-if="log.error" class="log-output mt-2 bg-red-50 text-red-700 rounded-lg overflow-auto max-h-28">{{ log.error }}</pre>
          <div v-if="!log.output && !log.error" class="text-xs text-slate-400 rounded-lg bg-slate-100 p-3">
            {{ $t('无输出内容') }}
          </div>
        </div>
      </div>
    </div>
  </BaseModal>
</template>
