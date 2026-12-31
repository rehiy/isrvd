<script lang="ts">
import * as yaml from 'js-yaml'
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerImageInfo, DockerNetworkInfo } from '@/service/types'

import ImageSelect from '@/component/docker/image-select.vue'
import BaseModal from '@/component/modal.vue'
import ToggleCard from '@/component/toggle-card.vue'

import CapSelect from './cap-select.vue'

@Component({
    expose: ['show'],
    components: { BaseModal, CapSelect, ImageSelect, ToggleCard },
    emits: ['success']
})
class ContainerCreateModal extends Vue {
    portal = usePortal()

    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    showAdvanced = false
    showSecurity = false

    formData = {
        image: '', name: '', envStr: '', portsStr: '', cmd: '',
        volumesStr: '', restart: 'always', network: '', memory: '',
        cpus: '', workdir: '', user: '', hostname: '',
        privileged: false, capAdd: [] as string[], capDrop: [] as string[]
    }

    images: DockerImageInfo[] = []
    networks: DockerNetworkInfo[] = []

    readonly restartOptions = [
        { value: 'always', label: '总是重启' },
        { value: 'unless-stopped', label: '除非手动停止' },
        { value: 'on-failure', label: '失败时重启' },
        { value: 'no', label: '不重启' }
    ]

    // ─── 计算属性 ───
    // 可选网络
    get networkOptions() {
        const options: { value: string; label: string }[] = [{ value: '', label: this.$t('不指定') }]
        this.networks.forEach(net => {
            options.push({ value: net.name, label: `${net.name} (${net.driver})` })
        })
        return options
    }

    // ─── 方法 ───
    // 加载本地镜像
    async loadImages() {
        const res = await api.dockerImageList(false)
        this.images = res.payload || []
    }

    // 加载网络，存在 sdnet 时默认选中
    async loadNetworks() {
        const res = await api.dockerNetworkList()
        this.networks = res.payload || []
        if (!this.formData.network && this.networks.some(n => n.name === 'sdnet')) {
            this.formData.network = 'sdnet'
        }
    }

    // 打开弹窗并加载可选项
    show() {
        this.resetForm()
        this.isOpen = true
        this.loadImages()
        this.loadNetworks()
    }

    // 恢复表单初始值
    resetForm() {
        Object.assign(this.formData, {
            image: '', name: '', envStr: '', portsStr: '', cmd: '',
            volumesStr: '', restart: 'always', network: '', memory: '',
            cpus: '', workdir: '', user: '', hostname: '',
            privileged: false, capAdd: [], capDrop: []
        })
        this.showAdvanced = false
        this.showSecurity = false
    }

    // 将表单转换为 Compose 配置，启动命令不合法时提示并返回空。
    buildYamlFromForm(): string {
        const svcName = this.formData.name.trim()
        const svc: Record<string, unknown> = {
            image: this.formData.image,
            restart: this.formData.restart || 'always',
        }

        const command = splitCommandArgs(this.formData.cmd)
        if (!command) {
            this.portal.showNotification('error', this.$t('启动命令中的引号未闭合'))
            return ''
        }
        if (command.length) {
            svc.command = command
        }
        if (this.formData.envStr.trim()) {
            // 兼容 KEY=VALUE 和 KEY: VALUE 格式，自动 strip 包裹引号
            const re = /^([^=:]+?)\s*[=:]\s*(['"]?)(.*)\2$/
            svc.environment = this.formData.envStr
                .split('\n')
                .map(e => e.trim())
                .filter(e => e)
                .map(e => e.replace(re, '$1=$3'))
        }
        if (this.formData.portsStr.trim()) {
            svc.ports = this.formData.portsStr.split('\n').filter(p => p.trim())
        }
        if (this.formData.volumesStr.trim()) {
            svc.volumes = this.formData.volumesStr.split('\n').filter(v => v.trim())
        }
        if (this.formData.network) {
            svc.networks = [this.formData.network]
        }
        if (this.formData.workdir) {
            svc.working_dir = this.formData.workdir
        }
        if (this.formData.user) {
            svc.user = this.formData.user
        }
        if (this.formData.hostname) {
            svc.hostname = this.formData.hostname
        }
        if (this.formData.privileged) {
            svc.privileged = true
        }
        if (this.formData.capAdd.length > 0) {
            svc.cap_add = this.formData.capAdd
        }
        if (this.formData.capDrop.length > 0) {
            svc.cap_drop = this.formData.capDrop
        }

        if (this.formData.memory || this.formData.cpus) {
            const limits: Record<string, unknown> = {}
            if (this.formData.memory) {
                limits.memory = `${this.formData.memory}m`
            }
            if (this.formData.cpus) {
                limits.cpus = parseFloat(this.formData.cpus)
            }
            svc.deploy = { resources: { limits } }
        }

        const doc: Record<string, unknown> = {
            name: svcName,
            services: { [svcName]: svc }
        }

        if (this.formData.network) {
            doc.networks = {
                [this.formData.network]: {
                    external: true,
                    name: this.formData.network
                }
            }
        }

        return yaml.dump(doc, { lineWidth: -1 })
    }

    // 以 Compose 项目的形式创建容器。
    async handleConfirm() {
        if (this.modalLoading) {
            return
        }
        const projectName = this.formData.name.trim()
        if (!projectName) {
            this.portal.showNotification('error', this.$t('请填写容器名称'))
            return
        }

        const content = this.buildYamlFromForm()
        if (!content) {
            return
        }

        this.modalLoading = true
        try {
            await api.composeDockerDeploy({ content })
            this.portal.showNotification('success', this.$t('容器创建成功'))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

// 先确定参数边界：Compose 在参数数组中插值，不会重新拆分插值后的值。
function splitCommandArgs(command: string): string[] | null {
    const args: string[] = []
    let expansionDepth = 0
    let quote = ''
    let word: string | undefined
    const append = (text: string) => { word = (word ?? '') + text }

    for (let i = 0; i < command.length; i++) {
        const char = command[i]
        const next = command[i + 1]
        if (char === '$' && (next === '$' || next === '{')) {
            if (next === '{') {
                expansionDepth++
            }
            append(char + next)
            i++
        } else if (expansionDepth) {
            if (char === '}') {
                expansionDepth--
            }
            append(char)
        } else if (char === '\\' && quote === '"') {
            const start = i
            while (command[i + 1] === '\\') {
                i++
            }
            if (command[i + 1] !== quote) {
                append(command.slice(start, i + 1))
                continue
            }
            const count = i - start + 1
            append('\\'.repeat(Math.floor(count / 2)))
            if (count % 2) {
                append(quote)
            } else {
                quote = ''
            }
            i++
        } else if (char === '\\' && !quote && /[\s"']/.test(next || '')) {
            append(next)
            i++
        } else if (quote) {
            if (char === quote) {
                quote = ''
            } else {
                append(char)
            }
        } else if ((char === '"' || char === "'") && (word === undefined || command[i - 1] === '=')) {
            quote = char
            append('')
        } else if (/\s/.test(char)) {
            if (word !== undefined) {
                args.push(word)
                word = undefined
            }
        } else {
            append(char)
        }
    }
    if (quote) {
        return null
    }
    if (word !== undefined) {
        args.push(word)
    }
    return args
}

export default toNative(ContainerCreateModal)
</script>

<template>
  <BaseModal ref="modalRef" v-model="isOpen" :title="$t('新建容器')" :loading="modalLoading" confirm-class="btn-emerald" :confirm-form="formId">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <!-- 基础设置 -->
      <div class="form-grid form-grid-sm gap-3">
        <div class="sm:col-span-2">
          <label :for="`${formId}-image`" class="form-label">{{ $t('镜像') }} <span class="text-red-500" aria-hidden="true">*</span></label>
          <ImageSelect :id="`${formId}-image`" v-model="formData.image" :images="images" :placeholder="$t('请输入或选择镜像名')" required />
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('容器名称') }} <span class="text-red-500">*</span></span>
            <input v-model="formData.name" type="text" :placeholder="$t('请输入容器名称')" required class="input" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('网络模式') }}</span>
            <select v-model="formData.network" class="input">
              <option v-for="opt in networkOptions" :key="opt.value" :value="opt.value">{{ $t(opt.label) }}</option>
            </select>
          </label>
        </div>
      </div>

      <!-- 端口映射 -->
      <div>
        <label class="block">
          <span class="form-label">{{ $t('端口映射') }}</span>
          <textarea v-model="formData.portsStr" rows="2" :placeholder="$t('请输入端口映射')" class="input font-mono text-sm"></textarea>
        </label>
        <p class="form-help">{{ $t('格式：主机端口:容器端口，如 8080:80，每行一条') }}</p>
      </div>

      <!-- 挂载映射 -->
      <div>
        <label class="block">
          <span class="form-label">{{ $t('挂载映射') }}</span>
          <textarea v-model="formData.volumesStr" rows="3" :placeholder="$t('请输入挂载映射')" class="input font-mono text-sm"></textarea>
        </label>
        <p class="form-help">{{ $t('格式：来源:容器路径[:ro]，如 ./data:/app/data:ro，每行一条') }}</p>
      </div>

      <!-- 环境变量 -->
      <div>
        <label class="block">
          <span class="form-label">{{ $t('环境变量') }}</span>
          <textarea v-model="formData.envStr" rows="2" :placeholder="$t('请输入环境变量')" class="input font-mono text-sm"></textarea>
        </label>
        <p class="form-help">{{ $t('每行一条，支持 KEY=value 或 KEY: value 格式') }}</p>
      </div>

      <!-- 高级选项 -->
      <div>
        <button type="button" class="form-disclosure" :aria-expanded="showAdvanced" @click="showAdvanced = !showAdvanced">
          <i class="fas fa-sliders w-4 shrink-0 text-center" aria-hidden="true"></i>
          <span>{{ $t('高级选项') }}</span>
          <i class="fas fa-chevron-down" aria-hidden="true"></i>
        </button>
        <div v-if="showAdvanced" class="mt-3 space-y-4">
          <div>
            <label class="block">
              <span class="form-label">{{ $t('启动命令') }}</span>
              <input v-model="formData.cmd" type="text" :placeholder="$t('请输入启动命令')" class="input font-mono text-sm" />
            </label>
          </div>
          <div class="form-grid form-grid-sm gap-3">
            <div>
              <label class="block">
                <span class="form-label">{{ $t('重启策略') }}</span>
                <select v-model="formData.restart" class="input">
                  <option v-for="opt in restartOptions" :key="opt.value" :value="opt.value">{{ $t(opt.label) }}</option>
                </select>
              </label>
            </div>
            <div>
              <label class="block">
                <span class="form-label">{{ $t('主机名') }}</span>
                <input v-model="formData.hostname" type="text" :placeholder="$t('请输入容器主机名')" class="input" />
              </label>
            </div>
          </div>
          <div class="form-grid form-grid-sm gap-3">
            <div>
              <label class="block">
                <span class="form-label">{{ $t('内存限制 (MB)') }}</span>
                <input v-model="formData.memory" type="number" :placeholder="$t('请输入内存限制（MB）')" class="input" />
              </label>
            </div>
            <div>
              <label class="block">
                <span class="form-label">{{ $t('CPU 限制 (核心)') }}</span>
                <input v-model="formData.cpus" type="number" step="any" :placeholder="$t('请输入 CPU 限制（核心数）')" class="input" />
              </label>
            </div>
          </div>
          <div class="form-grid form-grid-sm gap-3">
            <div>
              <label class="block">
                <span class="form-label">{{ $t('工作目录') }}</span>
                <input v-model="formData.workdir" type="text" :placeholder="$t('请输入工作目录')" class="input" />
              </label>
            </div>
            <div>
              <label class="block">
                <span class="form-label">{{ $t('运行用户') }}</span>
                <input v-model="formData.user" type="text" :placeholder="$t('请输入运行用户')" class="input" />
              </label>
            </div>
          </div>
        </div>
      </div>

      <!-- 安全配置 -->
      <div>
        <button type="button" class="form-disclosure" :aria-expanded="showSecurity" @click="showSecurity = !showSecurity">
          <i class="fas fa-shield-halved w-4 shrink-0 text-center" aria-hidden="true"></i>
          <span>{{ $t('安全配置') }}</span>
          <span v-if="formData.privileged || formData.capAdd?.length || formData.capDrop?.length" class="badge-xs bg-amber-100 text-amber-700">
            {{ [formData.privileged ? $t('特权') : '', formData.capAdd?.length ? `+${formData.capAdd.length}` : '', formData.capDrop?.length ? `-${formData.capDrop.length}` : ''].filter(Boolean).join(' ') }}
          </span>
          <i class="fas fa-chevron-down" aria-hidden="true"></i>
        </button>
        <div v-if="showSecurity" class="mt-3 space-y-4">
          <ToggleCard v-model="formData.privileged" :label="$t('特权模式')" :desc="$t('⚠️ 赋予容器所有主机权限，谨慎使用')" />
          <div>
            <label class="form-label">{{ $t('添加权限 (CapAdd)') }}</label>
            <CapSelect v-model="formData.capAdd" />
          </div>
          <div>
            <label class="form-label">{{ $t('移除权限 (CapDrop)') }}</label>
            <CapSelect v-model="formData.capDrop" />
          </div>
        </div>
      </div>
    </form>

    <template #confirm-text>{{ $t('新建') }}</template>
  </BaseModal>
</template>
