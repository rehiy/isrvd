<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { wsUrl } from '@/service/client'
import type { RemoteHostInfo } from '@/service/types'

import DetailToolbar from '@/component/detail-toolbar.vue'
import BaseModal from '@/component/modal.vue'

interface DesktopCertificate {
    address: string
    fingerprint: string
    previousFingerprint?: string
}

// RDP 使用键盘扫描码，扩展键以 0x100 标记。
const keys = new Map<string, number>()
const rows: [number, string][] = [
    [1, 'Escape Digit1 Digit2 Digit3 Digit4 Digit5 Digit6 Digit7 Digit8 Digit9 Digit0 Minus Equal Backspace Tab'],
    [16, 'KeyQ KeyW KeyE KeyR KeyT KeyY KeyU KeyI KeyO KeyP BracketLeft BracketRight Enter ControlLeft'],
    [30, 'KeyA KeyS KeyD KeyF KeyG KeyH KeyJ KeyK KeyL Semicolon Quote Backquote ShiftLeft Backslash'],
    [44, 'KeyZ KeyX KeyC KeyV KeyB KeyN KeyM Comma Period Slash ShiftRight NumpadMultiply AltLeft Space CapsLock'],
    [59, 'F1 F2 F3 F4 F5 F6 F7 F8 F9 F10 NumLock ScrollLock Numpad7 Numpad8 Numpad9 NumpadSubtract'],
    [75, 'Numpad4 Numpad5 Numpad6 NumpadAdd Numpad1 Numpad2 Numpad3 Numpad0 NumpadDecimal'],
    [87, 'F11 F12'], [0x11c, 'NumpadEnter ControlRight'], [0x135, 'NumpadDivide'], [0x138, 'AltRight'],
    [0x147, 'Home ArrowUp PageUp'], [0x14b, 'ArrowLeft'], [0x14d, 'ArrowRight'],
    [0x14f, 'End ArrowDown PageDown Insert Delete'], [0x15b, 'MetaLeft MetaRight ContextMenu']
]
for (const [start, row] of rows) {
    row.split(' ').forEach((key, i) => keys.set(key, start + i))
}

@Component({ components: { BaseModal, DetailToolbar } })
class DesktopPage extends Vue {
    @Ref readonly screen!: HTMLCanvasElement
    portal = usePortal()
    host: RemoteHostInfo | null = null
    resolution = '1280x720'
    connected = false
    failed = false
    certificate: DesktopCertificate | null = null
    private socket: WebSocket | null = null
    private pressed = new Set<number>()
    private destroyed = false

    get hostId() {
        return String(this.$route.params.id)
    }

    get desktopSize() {
        const [width, height] = this.resolution.split('x').map(Number)
        return { width, height }
    }

    get busy() {
        return this.socket !== null
    }

    async mounted() {
        try {
            const host = (await api.remoteHostInspect(this.hostId)).payload
            if (this.destroyed) {
                return
            }
            if (host?.protocol !== 'rdp' || !host.addr) {
                this.failed = true
                return
            }
            this.host = host
            this.connect()
        } catch {
            this.failed = true
        }
    }

    connect() {
        if (this.busy || !this.host) {
            return
        }
        this.failed = false
        const url = wsUrl('remote/rdp/' + encodeURIComponent(this.hostId) + '?token=' + encodeURIComponent(this.portal.token || ''))
        const ws = new WebSocket(url)
        this.socket = ws
        ws.binaryType = 'arraybuffer'
        ws.onopen = () => {
            ws.send(JSON.stringify(this.desktopSize))
        }
        ws.onmessage = ({ data }) => {
            if (typeof data === 'string') {
                this.receiveControl(data)
                return
            }
            if (!(data instanceof ArrayBuffer) || data.byteLength < 8) {
                this.failed = true
                this.disconnect()
                return
            }
            const header = new DataView(data)
            const x = header.getUint16(0, true)
            const y = header.getUint16(2, true)
            const width = header.getUint16(4, true)
            const height = header.getUint16(6, true)
            if (!width || !height || x + width > this.screen.width || y + height > this.screen.height
                || data.byteLength !== 8 + width * height * 4) {
                this.failed = true
                this.disconnect()
                return
            }
            const image = new ImageData(new Uint8ClampedArray(data, 8), width, height)
            this.screen.getContext('2d')?.putImageData(image, x, y)
            if (!this.connected) {
                this.connected = true
                void this.$nextTick(() => this.screen?.focus())
            }
        }
        ws.onclose = () => {
            this.failed = !this.connected
            this.disconnect()
        }
    }

    private receiveControl(data: string) {
        try {
            const message = JSON.parse(data)
            if (message.type === 'certificate-save-failed') {
                this.portal.showNotification('warning', this.$t('证书信任记录保存失败，本次连接仍有效'))
                return
            }
            if (message.type === 'certificate' && !this.connected && !this.certificate
                && typeof message.address === 'string' && /^[a-f0-9]{64}$/.test(message.fingerprint)
                && (message.previousFingerprint === undefined || /^[a-f0-9]{64}$/.test(message.previousFingerprint))) {
                this.certificate = message
                return
            }
        } catch {
            // 无效的控制消息按连接失败处理。
        }
        this.failed = true
        this.disconnect()
    }

    acceptCertificate(trust: 'once' | 'remember') {
        if (!this.certificate || this.socket?.readyState !== WebSocket.OPEN) {
            return
        }
        this.socket.send(JSON.stringify({ type: 'certificate', fingerprint: this.certificate.fingerprint, trust }))
        this.certificate = null
    }

    disconnect() {
        this.certificate = null
        if (this.socket) {
            this.socket.onclose = this.socket.onopen = this.socket.onmessage = null
            this.socket.close()
            this.socket = null
        }
        this.screen.getContext('2d')?.clearRect(0, 0, this.screen.width, this.screen.height)
        this.pressed.clear()
        this.connected = false
    }

    onResolutionChange(event: Event) {
        const select = event.target as HTMLSelectElement
        const value = select.value
        // 下拉中的全屏项是动作，选后恢复为当前分辨率展示。
        select.value = this.resolution
        if (value === 'fullscreen') {
            void this.screen?.requestFullscreen()
            return
        }
        if (value === this.resolution) {
            return
        }
        this.disconnect()
        this.resolution = value
        this.connect()
    }

    mouse(event: PointerEvent | WheelEvent) {
        const rect = this.screen.getBoundingClientRect()
        const x = Math.max(0, Math.min(this.screen.width - 1, Math.floor((event.clientX - rect.left) * this.screen.width / rect.width)))
        const y = Math.max(0, Math.min(this.screen.height - 1, Math.floor((event.clientY - rect.top) * this.screen.height / rect.height)))
        if (event instanceof WheelEvent) {
            if (event.deltaY) {
                this.sendInput({ type: 'wheel', x, y, delta: event.deltaY > 0 ? -120 : 120 })
            }
            return
        }
        const down = event.type === 'pointerdown'
        if (down) {
            this.screen.focus()
            this.screen.setPointerCapture(event.pointerId)
        }
        if (event.type === 'pointermove') {
            this.sendInput({ type: 'move', x, y })
            return
        }
        const button = ['left', 'middle', 'right'][event.button]
        if (button) {
            this.sendInput({ type: 'button', x, y, button, down })
        }
    }

    key(event: KeyboardEvent) {
        const code = keys.get(event.code)
        if (code) {
            this.sendKey(code, event.type === 'keydown')
        }
    }

    private sendInput(event: object) {
        if (this.socket?.readyState === WebSocket.OPEN) {
            this.socket.send(JSON.stringify(event))
        }
    }

    private sendKey(code: number, down: boolean) {
        if (down) {
            this.pressed.add(code)
        } else {
            this.pressed.delete(code)
        }
        this.sendInput({ type: 'key', code: code & 255, extended: code > 255, down })
    }

    releaseKeys() {
        this.pressed.forEach(code => this.sendKey(code, false))
    }

    ctrlAltDel() {
        const combo = [29, 56, 0x153]
        combo.forEach(code => this.sendKey(code, true))
        combo.reverse().forEach(code => this.sendKey(code, false))
        this.screen.focus()
    }

    beforeUnmount() {
        this.destroyed = true
        this.disconnect()
    }
}

export default toNative(DesktopPage)
</script>

<template>
  <div class="page page-viewport overflow-hidden">
    <DetailToolbar
      class="page-toolbar-static" icon="fa-desktop" icon-class="bg-teal-500"
      :title="host?.name || $t('远程桌面')"
      :subtitle="host?.addr || (failed ? '' : $t('正在加载主机信息...'))"
    >
      <template #actions="{ mobile }">
        <template v-if="connected">
          <button type="button" class="btn btn-secondary" :class="{ 'btn-square': mobile }" aria-label="Ctrl+Alt+Del" title="Ctrl+Alt+Del" @click="ctrlAltDel()">
            <i class="fas fa-keyboard" aria-hidden="true"></i><span v-if="!mobile">Ctrl+Alt+Del</span>
          </button>
          <select
            :value="resolution" class="select-sm" :class="{ 'w-24': mobile }"
            :aria-label="$t('分辨率')" @change="onResolutionChange"
          >
            <option value="1280x720">720p</option>
            <option value="1600x900">900p</option>
            <option value="1920x1080">1080p</option>
            <option value="fullscreen">{{ $t('全屏') }}</option>
          </select>
          <button type="button" class="btn btn-secondary" :class="{ 'btn-square': mobile }" :aria-label="$t('断开连接')" :title="$t('断开连接')" @click="disconnect()">
            <i class="fas fa-plug-circle-xmark" aria-hidden="true"></i><span v-if="!mobile">{{ $t('断开连接') }}</span>
          </button>
        </template>
      </template>
    </DetailToolbar>
    <form v-if="!connected" class="card p-4 space-y-4 max-w-md mx-auto my-4 w-full" @submit.prevent="connect">
      <p v-if="failed" role="alert" class="text-red-500">{{ $t('远程桌面连接失败') }}</p>
      <button v-if="busy" type="button" class="btn btn-secondary" @click="disconnect()">{{ $t('取消') }}</button>
      <button v-else class="btn btn-emerald" :disabled="!host">{{ $t('连接') }}</button>
    </form>
    <BaseModal
      :model-value="!!certificate" :title="$t(certificate?.previousFingerprint ? 'RDP 证书已变更' : '确认 RDP 证书')"
      :subtitle="certificate?.address" @cancel="disconnect" @confirm="acceptCertificate('once')"
    >
      <div v-if="certificate" class="space-y-4">
        <p>{{ $t('请通过可信渠道核对 SHA-256 指纹，确认后才会发送登录凭据。') }}</p>
        <dl class="space-y-3">
          <div v-if="certificate.previousFingerprint">
            <dt class="form-label">{{ $t('原证书指纹') }}</dt>
            <dd class="font-mono break-all">{{ certificate.previousFingerprint }}</dd>
          </div>
          <div>
            <dt class="form-label">{{ $t('SHA-256 证书指纹') }}</dt>
            <dd class="font-mono break-all">{{ certificate.fingerprint }}</dd>
          </div>
        </dl>
      </div>
      <template #cancel>
        <button type="button" class="btn btn-secondary" @click="disconnect">{{ $t('取消') }}</button>
        <button type="button" class="btn btn-secondary" @click="acceptCertificate('remember')">{{ $t('记住此证书') }}</button>
      </template>
      <template #confirm-text>{{ $t('仅信任本次') }}</template>
    </BaseModal>
    <div v-show="connected" class="terminal-pane min-h-0 flex items-center justify-center">
      <canvas
        ref="screen" :width="desktopSize.width" :height="desktopSize.height" tabindex="0" class="max-h-full max-w-full outline-none"
        @keydown.prevent="key" @keyup.prevent="key" @blur="releaseKeys" @contextmenu.prevent
        @pointerdown.prevent="mouse" @pointerup.prevent="mouse" @pointermove="mouse" @wheel.prevent="mouse"
      />
    </div>
  </div>
</template>
