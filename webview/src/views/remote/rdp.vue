<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'
import { wsUrl } from '@/service/client'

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

@Component
class DesktopPage extends Vue {
    @Ref readonly screen!: HTMLCanvasElement
    portal = usePortal()
    address = ''
    username = ''
    domain = ''
    password = ''
    bound = false
    trusted = false
    resolution = '1280x720'
    connected = false
    failed = false
    private socket: WebSocket | null = null
    private pressed = new Set<number>()
    private id = ''

    get desktopSize() {
        const [width, height] = this.resolution.split('x').map(Number)
        return { width, height }
    }

    get busy() {
        return this.socket !== null
    }

    async mounted() {
        this.id = String(this.$route.params.id)
        try {
            const host = (await api.remoteHostInspect(this.id)).payload
            if (host?.protocol !== 'rdp' || !host.addr) {
                this.failed = true
                return
            }
            this.address = host.addr
            this.bound = !!host.credentialId
            this.trusted = /^[0-9a-f]{64}$/i.test(host.certFingerprint || '')
        } catch {
            this.failed = true
        }
    }

    connect() {
        if (this.busy || !this.address || !this.trusted) {
            return
        }
        this.failed = false
        const url = wsUrl('remote/rdp/' + encodeURIComponent(this.id) + '?token=' + encodeURIComponent(this.portal.token || ''))
        const ws = new WebSocket(url)
        this.socket = ws
        ws.binaryType = 'arraybuffer'
        ws.onopen = () => {
            ws.send(JSON.stringify(this.bound ? this.desktopSize : { ...this.desktopSize, user: this.username, password: this.password, domain: this.domain }))
            this.password = ''
        }
        ws.onmessage = ({ data }) => {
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

    disconnect() {
        if (this.socket) {
            this.socket.onclose = this.socket.onopen = this.socket.onmessage = null
            this.socket.close()
            this.socket = null
        }
        this.screen.getContext('2d')?.clearRect(0, 0, this.screen.width, this.screen.height)
        this.pressed.clear()
        this.password = ''
        this.connected = false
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
        this.disconnect()
    }
}

export default toNative(DesktopPage)
</script>

<template>
  <div class="page page-viewport overflow-hidden">
    <div class="flex items-center gap-2 flex-wrap">
      <router-link to="/remote/hosts" class="btn btn-secondary">{{ $t('主机连接') }}</router-link>
      <span class="truncate flex-1">{{ address }}</span>
      <template v-if="connected">
        <button class="btn btn-secondary" @click="ctrlAltDel()">Ctrl+Alt+Del</button>
        <button class="btn btn-secondary" @click="screen.requestFullscreen()">{{ $t('全屏') }}</button>
        <button class="btn btn-red" @click="disconnect()">{{ $t('断开连接') }}</button>
      </template>
    </div>
    <form v-if="!connected" class="card p-4 space-y-4 max-w-md mx-auto w-full" @submit.prevent="connect">
      <h1 class="title-text">{{ $t('远程桌面') }}</h1>
      <label v-if="!bound" class="block"><span class="form-label">{{ $t('用户名') }}</span><input v-model.trim="username" class="input" autocomplete="username" required /></label>
      <label v-if="!bound" class="block"><span class="form-label">{{ $t('域（可选）') }}</span><input v-model.trim="domain" class="input" /></label>
      <label v-if="!bound" class="block"><span class="form-label">{{ $t('密码') }}</span><input v-model="password" class="input" type="password" autocomplete="off" required /></label>
      <label class="block">
        <span class="form-label">{{ $t('分辨率') }}</span>
        <select v-model="resolution" name="resolution" class="input" :disabled="busy">
          <option value="1280x720">1280 × 720</option>
          <option value="1600x900">1600 × 900</option>
          <option value="1920x1080">1920 × 1080</option>
        </select>
      </label>
      <p v-if="address && !trusted" class="text-red-500">{{ $t('请在主机配置中填写证书指纹') }}</p>
      <p v-if="failed" role="alert" class="text-red-500">{{ $t('远程桌面连接失败') }}</p>
      <button v-if="busy" type="button" class="btn btn-secondary" @click="disconnect()">{{ $t('取消') }}</button>
      <button v-else class="btn btn-emerald" :disabled="!address || !trusted">{{ $t('连接') }}</button>
    </form>
    <div v-show="connected" class="min-h-0 flex-1 flex items-center justify-center">
      <canvas
        ref="screen" :width="desktopSize.width" :height="desktopSize.height" tabindex="0" class="max-h-full max-w-full outline-none"
        @keydown.prevent="key" @keyup.prevent="key" @blur="releaseKeys" @contextmenu.prevent
        @pointerdown.prevent="mouse" @pointerup.prevent="mouse" @pointermove="mouse" @wheel.prevent="mouse"
      />
    </div>
  </div>
</template>
