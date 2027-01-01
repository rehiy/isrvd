<script lang="ts">
import type { UserInteraction } from '@devolutions/iron-remote-desktop'
import { markRaw } from 'vue'
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { wsUrl } from '@/service/client'

@Component
class DesktopPage extends Vue {
    @Ref readonly screen!: HTMLElement
    portal = usePortal()
    address = ''
    username = ''
    domain = ''
    password = ''
    busy = false
    connected = false
    failed = false
    desktop: UserInteraction | null = null
    private disposed = false
    private id = ''

    async mounted() {
        this.id = String(this.$route.params.id)
        try {
            const host = (await api.sshHostInspect(this.id)).payload
            if (this.disposed || host?.protocol !== 'rdp') {
                return
            }
            this.address = host.addr
            const [, rdp] = await Promise.all([
                import('@devolutions/iron-remote-desktop'),
                import('@devolutions/iron-remote-desktop-rdp')
            ])
            await rdp.init('error')
            if (this.disposed) {
                return
            }
            const element = document.createElement('iron-remote-desktop')
            Object.assign(element, { module: rdp.Backend, scale: 'fit' })
            element.className = 'block h-full w-full'
            element.addEventListener('ready', event => {
                const desktop: UserInteraction = (event as CustomEvent).detail.irgUserInteraction
                desktop.setEnableClipboard(false)
                this.desktop = markRaw(desktop)
            }, { once: true })
            this.screen.append(element)
        } catch {
            this.failed = true
        }
    }

    async connect() {
        const desktop = this.desktop
        if (!desktop || this.busy) {
            return
        }
        this.busy = true
        this.failed = false
        try {
            const rdp = await import('@devolutions/iron-remote-desktop-rdp')
            if (this.disposed) {
                return
            }
            const credentials = { username: this.username, password: this.password, domain: this.domain || undefined }
            this.password = ''
            const url = wsUrl('rdp/to/' + encodeURIComponent(this.id) + '?token=' + encodeURIComponent(this.portal.token || ''))
            const config = desktop.configBuilder()
                .withDestination(this.address)
                .withProxyAddress(url)
                .withAuthToken(this.id)
                .withExtension(rdp.credentialsCallback(() => credentials))
                .withExtension(rdp.enableCredssp(true))
                .withDesktopSize({ width: 1280, height: 720 })
                .build()
            const session = await desktop.connect(config)
            if (this.disposed) {
                desktop.shutdown()
                return
            }
            this.connected = true
            desktop.setVisibility(true)
            await session.run()
        } catch {
            this.failed = true
        } finally {
            this.busy = false
            this.connected = false
        }
    }

    beforeUnmount() {
        this.disposed = true
        this.password = ''
        if (this.connected) {
            this.desktop?.shutdown()
        }
    }
}

export default toNative(DesktopPage)
</script>

<template>
  <div class="page page-viewport overflow-hidden">
    <div class="flex items-center gap-2 flex-wrap">
      <router-link to="/ssh/hosts" class="btn btn-secondary">{{ $t('主机连接') }}</router-link>
      <span class="truncate flex-1">{{ address }}</span>
      <template v-if="connected">
        <button class="btn btn-secondary" @click="desktop?.ctrlAltDel()">Ctrl+Alt+Del</button>
        <button class="btn btn-secondary" @click="screen.requestFullscreen()">{{ $t('全屏') }}</button>
        <button class="btn btn-red" @click="desktop?.shutdown()">{{ $t('断开连接') }}</button>
      </template>
    </div>
    <form v-if="!connected" class="card p-4 space-y-4 max-w-md mx-auto w-full" @submit.prevent="connect">
      <h1 class="title-text">{{ $t('远程桌面') }}</h1>
      <label class="block"><span class="form-label">{{ $t('用户名') }}</span><input v-model.trim="username" class="input" autocomplete="username" required /></label>
      <label class="block"><span class="form-label">{{ $t('域（可选）') }}</span><input v-model.trim="domain" class="input" /></label>
      <label class="block"><span class="form-label">{{ $t('密码') }}</span><input v-model="password" class="input" type="password" autocomplete="off" required /></label>
      <p v-if="failed" role="alert" class="text-red-500">{{ $t('远程桌面连接失败') }}</p>
      <button class="btn btn-emerald" :disabled="!desktop || busy">{{ $t('连接') }}</button>
    </form>
    <div ref="screen" class="min-h-0 flex-1 overflow-hidden" :class="{ invisible: !connected }"></div>
  </div>
</template>
