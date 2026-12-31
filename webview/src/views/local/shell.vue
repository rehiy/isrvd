<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import { wsUrl } from '@/service/client'

import { TerminalPanel, WsTerminal } from '@/component/terminal'
import type { TerminalAdapter } from '@/component/terminal'

@Component({ components: { TerminalPanel } })
class Shell extends Vue {
    portal = usePortal()

    adapter: TerminalAdapter | null = null
    shellType = 'bash'

    // 终端是否已连接
    get connected() { return this.adapter?.connected ?? false }

    // 连接本机终端
    handleConnect() {
        if (this.connected) {
            return
        }
        this.adapter = new WsTerminal(wsUrl(`shell?token=${this.portal.token || ''}&shell=${encodeURIComponent(this.shellType)}`), true)
        this.portal.copilot.bindTerminal(this.$route.path, this.adapter, () => this.portal.hasPerm('GET /api/shell'))
    }

    // 断开终端并清除适配器
    handleDisconnect() {
        this.portal.copilot.unbindTerminal(this.adapter)
        this.adapter?.disconnect()
        this.adapter = null
    }

    mounted() {
        this.handleConnect()
    }

    unmounted() {
        this.handleDisconnect()
    }
}

export default toNative(Shell)
</script>

<template>
  <div class="h-[calc(100dvh-4rem)]">
    <div class="h-full page flex flex-col overflow-hidden">
      <!-- Toolbar -->
      <div class="page-toolbar page-toolbar-static">
        <div class="toolbar-desktop">
          <div class="title-group">
            <div class="page-icon bg-slate-700">
              <i class="fas fa-terminal text-white text-sm"></i>
            </div>
            <div>
              <h1 class="title-text">{{ $t('Shell 终端') }}</h1>
              <p class="title-subtitle">{{ $t('通过 Web 终端连接到远程服务器') }}</p>
            </div>
          </div>
          <div class="flex items-center gap-2">
            <select v-model="shellType" :aria-label="$t('Shell 终端')" :disabled="connected" class="w-28 select-sm">
              <option value="bash">bash</option>
              <option value="sh">sh</option>
              <option value="zsh">zsh</option>
              <option value="fish">fish</option>
              <option value="powershell">powershell</option>
              <option value="cmd">cmd</option>
            </select>
            <button v-if="!connected" class="btn btn-primary" @click="handleConnect()">
              <i class="fas fa-plug"></i>{{ $t('连接') }}
            </button>
            <button v-else class="btn btn-secondary" @click="handleDisconnect()">
              <i class="fas fa-plug-circle-xmark"></i>{{ $t('断开') }}
            </button>
          </div>
        </div>
        <div class="toolbar-mobile">
          <div class="title-group flex-1">
            <div class="page-icon bg-slate-700">
              <i class="fas fa-terminal text-white text-sm"></i>
            </div>
            <div class="min-w-0">
              <h1 class="title-text">{{ $t('Shell 终端') }}</h1>
              <p class="title-subtitle-truncate">{{ $t('Web 终端连接') }}</p>
            </div>
          </div>
          <div class="action-group">
            <select v-model="shellType" :aria-label="$t('Shell 终端')" :disabled="connected" class="w-24 select-sm">
              <option value="bash">bash</option>
              <option value="sh">sh</option>
              <option value="zsh">zsh</option>
              <option value="fish">fish</option>
              <option value="powershell">powershell</option>
              <option value="cmd">cmd</option>
            </select>
            <button v-if="!connected" class="btn btn-primary btn-square" :title="$t('连接')" @click="handleConnect()">
              <i class="fas fa-plug text-sm"></i>
            </button>
            <button v-else class="btn btn-secondary btn-square" :title="$t('断开连接')" @click="handleDisconnect()">
              <i class="fas fa-plug-circle-xmark text-sm"></i>
            </button>
          </div>
        </div>
      </div>

      <!-- 终端 -->
      <div class="terminal-pane">
        <TerminalPanel v-if="adapter" :adapter="adapter" />
      </div>
    </div>
  </div>
</template>
