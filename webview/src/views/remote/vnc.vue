<script lang="ts">
import RFB from '@novnc/novnc'
import { markRaw } from 'vue'
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { wsUrl } from '@/service/client'
import type { RemoteHostInfo } from '@/service/types'

import DetailToolbar from '@/component/detail-toolbar.vue'
import PageState from '@/component/page-state.vue'

@Component({ components: { DetailToolbar, PageState } })
class VNCPage extends Vue {
    @Ref readonly screen!: HTMLDivElement
    portal = usePortal()
    host: RemoteHostInfo | null = null
    client: RFB | null = null
    status: 'idle' | 'loading' | 'connected' | 'failed' = 'idle'
    private destroyed = false

    get hostId() {
        return String(this.$route.params.id)
    }

    mounted() {
        void this.connect()
    }

    async connect() {
        if (this.client || this.status === 'loading') {
            return
        }
        this.status = 'loading'
        try {
            const host = (await api.remoteHostInspect(this.hostId)).payload
            if (this.destroyed) {
                return
            }
            if (host?.protocol !== 'vnc' || !host.addr) {
                this.status = 'failed'
                return
            }
            this.host = host
            const token = encodeURIComponent(this.portal.token || '')
            const client = markRaw(new RFB(this.screen, wsUrl(`remote/vnc/${encodeURIComponent(this.hostId)}?token=${token}`)))
            client.scaleViewport = true
            this.client = client
            client.addEventListener('connect', () => {
                if (this.client === client) {
                    this.status = 'connected'
                }
            })
            client.addEventListener('disconnect', (event) => {
                if (this.client === client) {
                    this.status = this.status === 'connected' && event.detail.clean ? 'idle' : 'failed'
                    this.client = null
                }
            })
        } catch {
            this.status = 'failed'
        }
    }

    disconnect() {
        const client = this.client
        this.client = null
        this.status = 'idle'
        client?.disconnect()
    }

    beforeUnmount() {
        this.destroyed = true
        this.disconnect()
    }
}

export default toNative(VNCPage)
</script>

<template>
  <div class="page page-viewport overflow-hidden">
    <DetailToolbar class="page-toolbar-static" icon="fa-desktop" icon-class="bg-teal-500" :title="host?.name || $t('远程桌面')" :subtitle="host?.addr">
      <template #actions="{ mobile }">
        <template v-if="status === 'connected'">
          <button type="button" class="btn btn-secondary" :class="{ 'btn-square': mobile }" aria-label="Ctrl+Alt+Del" title="Ctrl+Alt+Del" @click="client?.sendCtrlAltDel()">
            <i class="fas fa-keyboard" aria-hidden="true"></i><span v-if="!mobile">Ctrl+Alt+Del</span>
          </button>
          <button type="button" class="btn btn-secondary" :class="{ 'btn-square': mobile }" :aria-label="$t('全屏')" :title="$t('全屏')" @click="screen.requestFullscreen()">
            <i class="fas fa-expand" aria-hidden="true"></i><span v-if="!mobile">{{ $t('全屏') }}</span>
          </button>
        </template>
        <button v-if="client" type="button" class="btn btn-secondary" :class="{ 'btn-square': mobile }" :aria-label="$t('断开连接')" :title="$t('断开连接')" @click="disconnect()">
          <i class="fas fa-plug-circle-xmark" aria-hidden="true"></i><span v-if="!mobile">{{ $t('断开连接') }}</span>
        </button>
        <button v-else type="button" class="btn btn-emerald" :class="{ 'btn-square': mobile }" :disabled="status === 'loading'" :aria-label="$t('连接')" :title="$t('连接')" @click="connect()">
          <i class="fas fa-plug" aria-hidden="true"></i><span v-if="!mobile">{{ $t('连接') }}</span>
        </button>
      </template>
    </DetailToolbar>
    <PageState v-if="status === 'loading'" loading />
    <PageState v-else-if="status === 'failed'" failed :title="$t('远程桌面连接失败')" />
    <div v-show="status === 'connected'" class="terminal-pane min-h-0">
      <div ref="screen" class="h-full w-full"></div>
    </div>
  </div>
</template>
