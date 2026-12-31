<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { wsUrl } from '@/service/client.ts'
import type { DockerContainerInfo } from '@/service/types'

import { TerminalPanel, WsTerminal } from '@/component/terminal'
import type { TerminalAdapter } from '@/component/terminal'
import TerminalFileLayout from '@/component/terminal/file-layout.vue'

import ContainerFilePanel from './widget/container-file-panel.vue'

@Component({ components: { TerminalPanel, TerminalFileLayout, ContainerFilePanel } })
class ContainerTerminal extends Vue {
    portal = usePortal()

    container: DockerContainerInfo | null = null
    adapter: TerminalAdapter | null = null
    shell = '/bin/sh'
    private destroyed = false

    // 当前路由中的容器 ID
    get containerId() { return this.$route.params.id as string }
    // 容器名称与镜像
    get containerLabel() { return this.container ? `${this.container.name || this.containerId} · ${this.container.image}` : this.containerId }
    // 终端是否已连接
    get connected() { return this.adapter?.connected ?? false }
    // 是否可连接终端
    get canConnect() { return this.portal.hasPerm('GET /api/docker/container/:id/exec') }

    // 核对容器后连接终端；无列表权限或查询失败时直接尝试连接。
    async loadContainer() {
        const id = this.containerId
        if (!this.portal.hasPerm('GET /api/docker/containers')) {
            this.handleConnect()
            return
        }
        try {
            const res = await api.dockerTerminalContainer(id)
            if (this.destroyed || id !== this.containerId) {
                return
            }
            this.container = (res.payload || []).find((c: DockerContainerInfo) => c.id === id) ?? null
            if (!this.container) {
                this.portal.showNotification('error', this.$t('容器不存在'))
                this.$router.push('/docker/containers')
                return
            }
            this.handleConnect()
        } catch {
            if (!this.destroyed && id === this.containerId) {
                this.handleConnect()
            }
        }
    }

    // 连接容器终端
    handleConnect() {
        if (this.connected || !this.canConnect) {
            return
        }
        this.adapter = new WsTerminal(wsUrl(`docker/container/${encodeURIComponent(this.containerId)}/exec?token=${this.portal.token ?? ''}&shell=${encodeURIComponent(this.shell)}`), true)
        this.portal.copilot.bindTerminal(this.$route.path, this.adapter, () => this.canConnect)
    }

    // 断开终端并清除适配器
    handleDisconnect() {
        this.portal.copilot.unbindTerminal(this.adapter)
        this.adapter?.disconnect()
        this.adapter = null
    }

    mounted() {
        return this.loadContainer()
    }

    beforeUnmount() {
        this.destroyed = true
        this.handleDisconnect()
    }
}

export default toNative(ContainerTerminal)
</script>

<template>
  <div class="h-[calc(100dvh-4rem)]">
    <div class="h-full page flex flex-col overflow-hidden">
      <!-- Toolbar -->
      <div class="page-toolbar page-toolbar-static">
        <div class="toolbar-desktop">
          <div class="flex items-center gap-3">
            <div :class="['page-icon', container?.state === 'running' ? 'bg-emerald-400' : 'bg-slate-400']">
              <i class="fas fa-terminal text-white text-sm"></i>
            </div>
            <div>
              <h1 class="title-text">{{ $t('容器终端') }}</h1>
              <p class="title-subtitle-truncate font-mono max-w-xs">{{ containerLabel }}</p>
            </div>
          </div>
          <div class="flex items-center gap-2">
            <select v-model="shell" :aria-label="$t('Shell 终端')" :disabled="connected" class="w-28 select-sm">
              <option value="/bin/sh">/bin/sh</option>
              <option value="/bin/bash">/bin/bash</option>
              <option value="/bin/ash">/bin/ash</option>
            </select>
            <button v-if="!connected" type="button" class="btn btn-emerald" @click="handleConnect()">
              <i class="fas fa-plug"></i>{{ $t('连接') }}
            </button>
            <button v-else type="button" class="btn btn-secondary" @click="handleDisconnect()">
              <i class="fas fa-plug-circle-xmark"></i>{{ $t('断开') }}
            </button>
          </div>
        </div>
        <div class="toolbar-mobile">
          <div class="title-group flex-1">
            <div :class="['page-icon', container?.state === 'running' ? 'bg-emerald-400' : 'bg-slate-400']">
              <i class="fas fa-terminal text-white text-sm"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ $t('容器终端') }}</h1>
              <p class="title-subtitle-truncate font-mono">{{ containerLabel }}</p>
            </div>
          </div>
          <div class="action-group-sm">
            <select v-model="shell" :aria-label="$t('Shell 终端')" :disabled="connected" class="w-24 select-sm">
              <option value="/bin/sh">/bin/sh</option>
              <option value="/bin/bash">/bin/bash</option>
              <option value="/bin/ash">/bin/ash</option>
            </select>
            <button v-if="!connected" type="button" class="btn btn-emerald btn-square" :title="$t('连接')" @click="handleConnect()">
              <i class="fas fa-plug text-sm"></i>
            </button>
            <button v-else type="button" class="btn btn-secondary btn-square" :title="$t('断开')" @click="handleDisconnect()">
              <i class="fas fa-plug-circle-xmark text-sm"></i>
            </button>
          </div>
        </div>
      </div>

      <!-- 主内容区：终端 + 分隔条 + 文件管理 -->
      <TerminalFileLayout>
        <template #terminal>
          <TerminalPanel v-if="adapter" :adapter="adapter" />
        </template>
        <template #files>
          <ContainerFilePanel :container-id="containerId" />
        </template>
      </TerminalFileLayout>
    </div>
  </div>
</template>
