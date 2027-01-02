<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { wsUrl } from '@/service/client'
import type { RemoteHostInfo } from '@/service/types'

import DetailToolbar from '@/component/detail-toolbar.vue'
import { TerminalPanel, WsTerminal } from '@/component/terminal'
import type { TerminalAdapter } from '@/component/terminal'
import TerminalFileLayout from '@/component/terminal/file-layout.vue'

import SftpPanel from './widget/sftp-panel.vue'

@Component({ components: { DetailToolbar, TerminalPanel, TerminalFileLayout, SftpPanel } })
class SSHClientPage extends Vue {
    portal = usePortal()

    host: RemoteHostInfo | null = null
    adapter: TerminalAdapter | null = null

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
        const token = encodeURIComponent(this.portal.token || '')
        this.adapter = new WsTerminal(wsUrl(`remote/ssh/${encodeURIComponent(this.hostId)}?token=${token}`))
    }

    async mounted() {
        this.handleReconnect()
        try {
            this.host = (await api.remoteHostInspect(this.hostId)).payload || null
        } catch {}
    }
}

export default toNative(SSHClientPage)
</script>

<template>
  <div class="page page-viewport overflow-hidden">
    <DetailToolbar
      class="page-toolbar-static" icon="fa-terminal" icon-class="bg-teal-500"
      :title="host?.name || $t('SSH 终端')"
      :subtitle="host ? `${host.user} @ ${host.addr}` : $t('正在加载主机信息...')"
    >
      <template #actions="{ mobile }">
        <button v-if="!connected" type="button" class="btn btn-emerald" :class="{ 'btn-square': mobile }" :aria-label="$t('连接终端')" @click="handleReconnect()">
          <i class="fas fa-plug" aria-hidden="true"></i><span v-if="!mobile">{{ $t('连接终端') }}</span>
        </button>
        <button v-else type="button" class="btn btn-secondary" :class="{ 'btn-square': mobile }" :aria-label="$t('断开连接')" @click="handleDisconnect()">
          <i class="fas fa-plug-circle-xmark" aria-hidden="true"></i><span v-if="!mobile">{{ $t('断开连接') }}</span>
        </button>
      </template>
    </DetailToolbar>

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
</template>
