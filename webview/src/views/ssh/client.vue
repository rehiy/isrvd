<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { wsUrl } from '@/service/client.ts'
import type { SSHHostInfo } from '@/service/types'

import { TerminalPanel, WsTerminal } from '@/component/terminal'
import type { TerminalAdapter } from '@/component/terminal'
import TerminalFileLayout from '@/component/terminal/file-layout.vue'

import SftpPanel from './widget/sftp-panel.vue'

@Component({ components: { TerminalPanel, TerminalFileLayout, SftpPanel } })
class SSHClientPage extends Vue {
    portal = usePortal()

    host: SSHHostInfo | null = null
    adapter: TerminalAdapter | null = null
    private destroyed = false

    // 当前路由中的主机 ID
    get hostId() { return this.$route.params.id as string }
    // 终端是否已连接
    get connected() { return this.adapter?.connected ?? false }

    // 断开终端并清除适配器
    handleDisconnect() {
        this.adapter?.disconnect()
        this.adapter = null
    }

    // 重新连接终端
    handleReconnect() {
        this.adapter = new WsTerminal(wsUrl(`ssh/to/${encodeURIComponent(this.hostId)}?token=${this.portal.token || ''}`))
    }

    async mounted() {
        const id = this.hostId
        try {
            this.host = (await api.sshHostInspect(id)).payload || null
        } catch {}
        if (!this.destroyed && id === this.hostId) {
            this.handleReconnect()
        }
    }

    beforeUnmount() {
        this.destroyed = true
    }
}

export default toNative(SSHClientPage)
</script>

<template>
  <div class="h-[calc(100dvh-4rem)]">
    <div class="h-full page flex flex-col overflow-hidden">
      <!-- Toolbar -->
      <div class="page-toolbar page-toolbar-static">
        <div class="toolbar-desktop">
          <div class="title-group flex-1">
            <div class="page-icon bg-teal-500">
              <i class="fas fa-terminal text-white text-sm"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ host?.name || $t('SSH 终端') }}</h1>
              <p class="title-subtitle-truncate">{{ host ? `${host.user} @ ${host.addr}` : $t('正在加载主机信息...') }}</p>
            </div>
          </div>
          <div class="action-group">
            <button v-if="!connected" type="button" class="btn btn-emerald" @click="handleReconnect()">
              <i class="fas fa-plug" aria-hidden="true"></i>{{ $t('连接终端') }}
            </button>
            <button v-else type="button" class="btn btn-secondary" @click="handleDisconnect()">
              <i class="fas fa-plug-circle-xmark" aria-hidden="true"></i>{{ $t('断开连接') }}
            </button>
          </div>
        </div>
        <div class="toolbar-mobile">
          <div class="title-group flex-1">
            <div class="page-icon bg-teal-500">
              <i class="fas fa-terminal text-white text-sm"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ host?.name || $t('SSH 终端') }}</h1>
              <p class="title-subtitle-truncate">{{ host ? `${host.user} @ ${host.addr}` : $t('正在加载主机信息...') }}</p>
            </div>
          </div>
          <div class="action-group-sm">
            <button v-if="!connected" type="button" class="btn btn-emerald btn-square" :aria-label="$t('连接终端')" @click="handleReconnect()">
              <i class="fas fa-plug" aria-hidden="true"></i>
            </button>
            <button v-else type="button" class="btn btn-secondary btn-square" :aria-label="$t('断开连接')" @click="handleDisconnect()">
              <i class="fas fa-plug-circle-xmark" aria-hidden="true"></i>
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
          <SftpPanel :host-id="hostId" />
        </template>
      </TerminalFileLayout>
    </div>
  </div>
</template>
