<script lang="ts">
import * as yaml from 'js-yaml'
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { ComposeDeployTarget, ComposeMarketplacePick } from '@/service/types'

import ComposeEditor from '@/component/compose/compose-editor.vue'

import { takeMarketplacePick } from './marketplace-pick'

@Component({
    components: { ComposeEditor }
})
class ComposeDeploy extends Vue {
    portal = usePortal()
    @Prop({ type: String, required: true }) readonly target!: ComposeDeployTarget

    // ─── 数据属性 ───
    loading = false

    // 部署参数
    initURL = ''
    initFile: File | null = null
    content = ''
    envContent = ''
    envTouched = false
    activeFile: 'compose.yml' | '.env' = 'compose.yml'

    // 预填态（来自应用市场一键选择）：仅用于头部提示徽章，不锁定输入
    fromMarketplace = false

    // ─── 计算属性 ───
    // 部署目标名称
    get deployTitle(): string {
        return this.target === 'swarm' ? this.$t('Swarm 服务') : this.$t('单机容器')
    }

    // ─── 方法 ───
    // 载入应用市场模板，缺少项目名时自动补充。
    onMarketplacePick(payload: ComposeMarketplacePick) {
        let composeContent = payload.compose
        try {
            const doc = yaml.load(composeContent)
            if (doc && typeof doc === 'object' && !Array.isArray(doc) && !Object.prototype.hasOwnProperty.call(doc, 'name')) {
                const marker = /^\uFEFF?---[ \t]*(?:#[^\r\n]*)?(?:\r\n|\r|\n)/m.exec(composeContent)
                const offset = marker ? marker.index + marker[0].length : Number(composeContent.startsWith('\uFEFF'))
                const candidate = composeContent.slice(0, offset) + yaml.dump({ name: payload.name }) + composeContent.slice(offset)
                yaml.load(candidate)
                composeContent = candidate
            }
        } catch (e) {
            const msg = e instanceof Error ? e.message : this.$t('未知错误')
            this.portal.showNotification('warning', this.$t('模板格式异常，已按原文加载：{0}', msg))
        }
        this.content = composeContent
        this.activeFile = 'compose.yml'
        this.initURL = payload.initURL || ''
        this.fromMarketplace = true
    }

    // 选择初始化文件，并清除已填的下载地址
    onInitFileChange(e: Event) {
        const input = e.target as HTMLInputElement
        const file = input.files?.[0] ?? null
        this.initFile = file
        if (file) {
            this.initURL = ''
        }
    }

    // 清除初始化文件
    clearInitFile() {
        this.initFile = null
        const input = this.$refs.fileInput as HTMLInputElement | undefined
        if (input) {
            input.value = ''
        }
    }

    // 更新 .env 内容并标记已修改
    onEnvContentChange(value: string) {
        this.envContent = value
        this.envTouched = true
    }

    // 提交前校验：不通过时弹出提示并返回 false
    validateDeploy(): boolean {
        const notify = (type: 'warning' | 'error', message: string) => {
            this.portal.showNotification(type, message)
            return false
        }
        if (!this.portal.initialized) {
            return notify('warning', this.$t('正在加载部署权限…'))
        }
        if (!this.portal.hasPerm(`POST /api/compose/${this.target}`)) {
            const { compose, [this.target]: targetAvailable } = this.portal.serviceAvailability
            return notify('error', compose && targetAvailable
                ? this.$t('当前账号没有部署权限')
                : this.$t('当前部署目标不可用'))
        }
        if (!this.content.trim()) {
            return notify('warning', this.$t('请先填写 compose.yml'))
        }
        try {
            const doc = yaml.load(this.content) as Record<string, unknown> | null
            if (!doc || typeof doc.name !== 'string' || !doc.name.trim()) {
                return notify('error', this.$t('请在 compose.yml 顶层添加非空的项目名，例如 name: my-app'))
            }
        } catch (error) {
            if (error instanceof yaml.YAMLException && error.mark) {
                return notify('error', this.$t('compose.yml 第 {0} 行附近有 YAML 语法错误', error.mark.line + 1))
            }
            return notify('error', this.$t('compose.yml 无法解析，请检查 YAML 格式'))
        }
        return true
    }

    // 部署 Compose，成功后跳转到对应列表。
    async handleDeploy() {
        if (this.loading || !this.validateDeploy()) {
            return
        }

        const target = this.target
        this.loading = true
        try {
            const res = target === 'swarm'
                ? await api.composeSwarmDeploy({
                    content: this.content,
                    envContent: this.envTouched ? this.envContent : undefined,
                    initURL: this.initURL.trim() || undefined,
                    initFile: this.initFile ?? undefined,
                })
                : await api.composeDockerDeploy({
                    content: this.content,
                    envContent: this.envTouched ? this.envContent : undefined,
                    initURL: this.initURL.trim() || undefined,
                    initFile: this.initFile ?? undefined,
                })
            const projectName = res.payload?.projectName || ''
            const created = res.payload?.items || []
            const label = target === 'swarm' ? this.$t('服务') : this.$t('容器')
            this.portal.showNotification('success', this.$t('{0} 部署成功，已创建 {1} 个{2}', projectName, created.length, label))

            // 成功后跳转到对应列表页
            if (target === 'swarm') {
                this.$router.push('/swarm/services')
            } else {
                this.$router.push('/docker/containers')
            }
        } finally {
            this.loading = false
        }
    }

    // 恢复表单初始值
    resetForm() {
        this.activeFile = 'compose.yml'
        this.content = ''
        this.envContent = ''
        this.envTouched = false
        this.initURL = ''
        this.initFile = null
        const input = this.$refs.fileInput as HTMLInputElement | undefined
        if (input) {
            input.value = ''
        }
        this.fromMarketplace = false
    }

    // ─── 生命周期 ───
    mounted() {
        const pick = takeMarketplacePick(this.target, this.portal.sessionVersion)
        if (pick) {
            this.onMarketplacePick(pick)
        }
    }
}

export default toNative(ComposeDeploy)
</script>

<template>
  <div>
    <div class="page editor-page">
      <!-- Toolbar -->
      <div class="page-toolbar">
        <div class="toolbar-desktop">
          <div class="flex items-center gap-3">
            <div class="page-icon bg-amber-500">
              <i class="fas fa-file-code text-white"></i>
            </div>
            <div>
              <h1 class="title-text">{{ deployTitle }}</h1>
              <p class="title-subtitle">{{ $t('直接粘贴 compose.yml，或从左侧应用市场选择模板后回填') }}</p>
            </div>
          </div>
          <div class="action-group">
            <button type="button" :disabled="loading" class="btn btn-secondary" @click="resetForm()">
              <i class="fas fa-rotate-left"></i>{{ $t('清空') }}
            </button>
            <button type="button" :disabled="loading" :aria-busy="loading" class="btn btn-emerald" @click="handleDeploy()">
              <i v-if="loading" class="fas fa-spinner fa-spin"></i>
              <i v-else class="fas fa-plus" aria-hidden="true"></i>
              <span>{{ $t('部署') }}</span>
            </button>
          </div>
        </div>
        <div class="toolbar-mobile">
          <div class="title-group flex-1">
            <div class="page-icon bg-amber-500">
              <i class="fas fa-file-code text-white"></i>
            </div>
            <div class="min-w-0 flex-1">
              <h1 class="title-text">{{ deployTitle }}</h1>
              <p class="title-subtitle-truncate">{{ $t('粘贴 compose.yml，或从应用市场回填') }}</p>
            </div>
          </div>
          <div class="action-group-sm">
            <button type="button" :disabled="loading" class="btn btn-secondary btn-square" :title="$t('清空')" @click="resetForm()">
              <i class="fas fa-rotate-left"></i>
            </button>
            <button type="button" :disabled="loading" :aria-busy="loading" class="btn btn-emerald btn-square" :title="$t('部署')" @click="handleDeploy()">
              <i v-if="loading" class="fas fa-spinner fa-spin"></i>
              <i v-else class="fas fa-plus" aria-hidden="true"></i>
            </button>
          </div>
        </div>
      </div>

      <!-- 表单 -->
      <div class="card-body gap-4">
        <section class="flex min-h-min flex-1 flex-col gap-3" :aria-label="$t('配置文件')" :aria-busy="loading">
          <div class="tab-group w-fit shrink-0 lg:hidden" role="group" :aria-label="$t('配置文件')">
            <button type="button" class="tab-btn font-mono" :class="activeFile === 'compose.yml' ? 'tab-btn-active' : 'tab-btn-inactive'" :aria-pressed="activeFile === 'compose.yml'" :disabled="loading" @click="activeFile = 'compose.yml'">compose.yml</button>
            <button type="button" class="tab-btn font-mono" :class="activeFile === '.env' ? 'tab-btn-active' : 'tab-btn-inactive'" :aria-pressed="activeFile === '.env'" :disabled="loading" @click="activeFile = '.env'">.env</button>
          </div>
          <div class="grid min-h-min flex-1 gap-4 lg:grid-cols-2">
            <div class="flex min-h-min min-w-0 flex-col" :class="activeFile === 'compose.yml' ? '' : 'hidden lg:flex'" @focusin="activeFile = 'compose.yml'">
              <ComposeEditor v-model="content" class="editor-file" :disabled="loading" :line-wrapping="false" height="100%">
                <template #help>
                  <p v-if="fromMarketplace" class="form-help">{{ $t('已从应用市场预填模板，可在此基础上直接部署或调整后再部署') }}</p>
                </template>
              </ComposeEditor>
            </div>
            <div class="flex min-h-min min-w-0 flex-col" :class="activeFile === '.env' ? '' : 'hidden lg:flex'" @focusin="activeFile = '.env'">
              <ComposeEditor filename=".env" class="editor-file" :model-value="envContent" :disabled="loading" :line-wrapping="false" height="100%" @update:model-value="onEnvContentChange">
                <template #help>
                  <p class="form-help">{{ $t('每行 KEY=VALUE，用于 Compose 变量插值') }}</p>
                  <p v-if="fromMarketplace" class="form-help lg:hidden">{{ $t('已从应用市场预填模板，可在此基础上直接部署或调整后再部署') }}</p>
                </template>
              </ComposeEditor>
            </div>
          </div>
        </section>

        <!-- 附加文件 -->
        <div class="shrink-0">
          <label class="form-label">{{ $t('附加文件') }}</label>
          <div class="flex items-center gap-2">
            <input v-model="initURL" type="text" :placeholder="$t('请输入 zip 下载 URL')" class="input min-w-0 flex-1" :disabled="loading || !!initFile" />
            <span class="text-xs text-slate-400 flex-shrink-0">{{ $t('或') }}</span>
            <!-- 隐藏真实 input，用自定义按钮触发 -->
            <label
              :class="['inline-flex min-w-0 max-w-1/2 items-center gap-1.5 form-control px-4 rounded-xl border text-sm font-medium cursor-pointer transition-colors select-none',
                       loading ? 'opacity-50 cursor-not-allowed' : 'bg-white border-slate-200 text-slate-600 hover:border-slate-300 hover:bg-slate-50',
                       initFile ? 'border-blue-300 bg-blue-50 text-blue-600' : '']"
            >
              <i class="fas fa-paperclip flex-shrink-0"></i>
              <span class="truncate" :title="initFile?.name">{{ initFile ? initFile.name : $t('上传 zip') }}</span>
              <i v-if="initFile" class="fas fa-xmark flex-shrink-0 ml-1 hover:text-red-500" @click.prevent="clearInitFile()"></i>
              <input ref="fileInput" type="file" accept=".zip,application/zip" class="hidden" :disabled="loading" @change="onInitFileChange" />
            </label>
          </div>
          <p class="form-help">
            {{ $t('选填，URL 与上传文件二选一，仅支持 .zip 格式，部署前解压到项目目录') }}
            <template v-if="target === 'swarm'">
              ；
              <span class="mt-1 text-xs text-amber-700">
                {{ $t('Swarm 模式下，附加文件仅落盘到管理节点；如需各节点共享，请将容器数据根目录配置为 NFS 等共享存储') }}
              </span>
            </template>
          </p>
        </div>
      </div>
    </div>
  </div>
</template>
