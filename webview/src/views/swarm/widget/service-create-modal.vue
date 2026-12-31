<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import api from '@/service/api'
import type { DockerImageInfo, DockerNetworkInfo, SwarmNodeInfo } from '@/service/types'

import ImageSelect from '@/component/docker/image-select.vue'
import BaseModal from '@/component/modal.vue'

@Component({
    expose: ['show'],
    components: { BaseModal, ImageSelect },
    emits: ['success']
})
class ServiceCreateModal extends Vue {
    @Setup(useId) readonly formId!: string

    // ─── 数据属性 ───
    isOpen = false
    modalLoading = false
    showAdvanced = false
    form = { name: '', image: '', mode: 'replicated', replicas: 1, env: '', args: '', network: '', node: '', ports: '', mounts: '' }
    images: DockerImageInfo[] = []
    networks: DockerNetworkInfo[] = []
    nodes: SwarmNodeInfo[] = []

    // ─── 方法 ───
    // 加载镜像、网络和可用节点，单项失败不影响其他选项。
    async loadResources() {
        const [imgRes, netRes, nodeRes] = await Promise.allSettled([
            api.dockerImageList(false),
            api.dockerNetworkList(),
            api.swarmNodeList(),
        ])
        if (imgRes.status === 'fulfilled') {
            this.images = imgRes.value.payload || []
        }
        if (netRes.status === 'fulfilled') {
            this.networks = (netRes.value.payload || []).filter((n: DockerNetworkInfo) =>
                n.driver === 'overlay' || n.driver === 'host' || n.driver === 'bridge'
            )
            if (!this.form.network && this.networks.some(n => n.name === 'sdnet')) {
                this.form.network = 'sdnet'
            }
        }
        if (nodeRes.status === 'fulfilled') {
            this.nodes = (nodeRes.value.payload || []).filter((node: SwarmNodeInfo) =>
                node.state === 'ready' && node.availability === 'active'
            )
        }
    }

    // 打开弹窗
    show() {
        this.form = { name: '', image: '', mode: 'replicated', replicas: 1, env: '', args: '', network: '', node: '', ports: '', mounts: '' }
        this.showAdvanced = false
        this.isOpen = true
        this.loadResources()
    }

    // 解析表单并创建服务。
    async handleConfirm() {
        if (this.modalLoading || !this.form.name.trim()) {
            return
        }
        this.modalLoading = true
        try {
            const parseLines = (s: string) => s.split('\n').map(l => l.trim()).filter(Boolean)
            const parsePorts = (s: string) => parseLines(s).map(l => {
                const [pub, rest] = l.split(':')
                const [tgt, proto] = (rest || pub).split('/')
                const publishedPort = parseInt(pub) || 0
                const targetPort = parseInt(tgt)
                return { protocol: proto || 'tcp', targetPort, publishedPort, publishMode: 'ingress' }
            })
            const parseMounts = (s: string) => parseLines(s).map(l => {
                const parts = l.split(':')
                return { type: 'bind', source: parts[0], target: parts[1] || parts[0], readOnly: false }
            })

            await api.swarmServiceCreate({
                name: this.form.name.trim(),
                image: this.form.image,
                mode: this.form.mode,
                replicas: this.form.replicas,
                env: parseLines(this.form.env),
                args: parseLines(this.form.args),
                networks: this.form.network ? [this.form.network] : [],
                constraints: this.form.node ? ['node.hostname == ' + this.form.node] : [],
                ports: parsePorts(this.form.ports),
                mounts: parseMounts(this.form.mounts)
            })
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(ServiceCreateModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="$t('新建服务')" :loading="modalLoading" :confirm-disabled="!form.name.trim()" :confirm-form="formId" confirm-class="btn-emerald">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <!-- 基础设置 -->
      <div class="form-grid form-grid-sm gap-3">
        <div class="sm:col-span-2">
          <label :for="`${formId}-image`" class="form-label">{{ $t('镜像') }} <span class="text-red-500" aria-hidden="true">*</span></label>
          <ImageSelect :id="`${formId}-image`" v-model="form.image" :images="images" :placeholder="$t('请输入或选择镜像名')" required />
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('服务名') }} <span class="text-red-500">*</span></span>
            <input v-model="form.name" type="text" :placeholder="$t('请输入服务名')" required class="input" />
          </label>
        </div>
        <div>
          <label class="block">
            <span class="form-label">{{ $t('运行节点') }}</span>
            <select v-model="form.node" class="input">
              <option value="">{{ $t('不指定') }}</option>
              <option v-for="node in nodes" :key="node.id" :value="node.hostname">
                {{ node.hostname }} ({{ node.role }})
              </option>
            </select>
          </label>
        </div>
        <div class="sm:col-span-2">
          <label class="block">
            <span class="form-label">{{ $t('网络') }}</span>
            <select v-model="form.network" class="input">
              <option value="">{{ $t('不指定') }}</option>
              <option v-for="net in networks" :key="net.id" :value="net.name">
                {{ net.name }} ({{ net.driver }})
              </option>
            </select>
          </label>
        </div>
      </div>

      <!-- 端口映射 -->
      <div>
        <label class="block">
          <span class="form-label">{{ $t('端口映射') }}</span>
          <textarea v-model="form.ports" rows="2" class="input font-mono text-sm"></textarea>
        </label>
        <p class="form-help">{{ $t('可选') }} · {{ $t('每行一条，格式：宿主端口:容器端口/协议，例如：8080:80/tcp') }}</p>
      </div>

      <!-- 目录挂载 -->
      <div>
        <label class="block">
          <span class="form-label">{{ $t('目录挂载') }}</span>
          <textarea v-model="form.mounts" rows="2" class="input font-mono text-sm"></textarea>
        </label>
        <p class="form-help">{{ $t('可选') }} · {{ $t('每行一条，格式：宿主路径:容器路径，例如：/data:/app/data') }}</p>
      </div>

      <!-- 环境变量 -->
      <div>
        <label class="block">
          <span class="form-label">{{ $t('环境变量') }}</span>
          <textarea v-model="form.env" rows="2" class="input font-mono text-sm"></textarea>
        </label>
        <p class="form-help">{{ $t('可选') }} · {{ $t('每行一条，格式：KEY=value，例如：APP_ENV=production') }}</p>
      </div>

      <!-- 高级选项 -->
      <div>
        <button type="button" class="form-disclosure" :aria-expanded="showAdvanced" @click="showAdvanced = !showAdvanced">
          <i class="fas fa-sliders w-4 shrink-0 text-center" aria-hidden="true"></i>
          <span>{{ $t('高级选项') }}</span>
          <i class="fas fa-chevron-down" aria-hidden="true"></i>
        </button>
        <div v-if="showAdvanced" class="mt-3 space-y-4">
          <div class="form-grid form-grid-sm gap-3">
            <div>
              <label class="block">
                <span class="form-label">{{ $t('模式') }}</span>
                <select v-model="form.mode" class="input">
                  <option value="replicated">Replicated</option>
                  <option value="global">Global</option>
                </select>
              </label>
            </div>
            <div v-if="form.mode === 'replicated'">
              <label class="block">
                <span class="form-label">{{ $t('副本数') }}</span>
                <input v-model.number="form.replicas" type="number" min="1" class="input" />
              </label>
            </div>
          </div>
          <div>
            <label class="block">
              <span class="form-label">{{ $t('启动参数') }}</span>
              <input v-model="form.args" type="text" class="input font-mono text-sm" />
            </label>
            <p class="form-help">{{ $t('可选') }}</p>
          </div>
        </div>
      </div>
    </form>

    <template #confirm-text>{{ $t('新建') }}</template>
  </BaseModal>
</template>
