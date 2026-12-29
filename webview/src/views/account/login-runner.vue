<script lang="ts">
import { Component, Ref, Vue, toNative } from 'vue-facing-decorator'

import { withLocalStorage } from '@/helper/dom'

import BaseModal from '@/component/modal.vue'

const HI_KEY = 'isrvd-runner-hi'
const STAGE_W = 680
const STAGE_H = 220
const GROUND_Y = 178
const RUNNER_X = 64
const RUNNER_W = 58
const RUNNER_H = 30
const GRAVITY = 2150
const JUMP_VY = -700
const FAST_FALL_G = 4600

interface Obstacle {
    x: number
    w: number
    h: number
    y: number
    kind: 'crate' | 'rack' | 'drone'
}

interface DustParticle {
    x: number
    y: number
    vx: number
    vy: number
    life: number
    maxLife: number
    size: number
}

interface SpeedLine {
    x: number
    y: number
    len: number
    alpha: number
}

function runnerPalette(canvas: HTMLCanvasElement) {
    const style = getComputedStyle(canvas)
    const color = (name: string) => style.getPropertyValue(`--runner-${name}`).trim()
    return {
        ground: color('ground'), tick: color('tick'), dust: color('dust'), streak: color('streak'),
        drone: color('drone'), window: color('window'), rotor: color('rotor'),
        rack: color('rack'), led: color('led'), crate: color('crate'), stripe: color('stripe'), leg: color('leg')
    }
}

@Component({
    components: { BaseModal },
    emits: ['close']
})
class LoginRunner extends Vue {
    @Ref readonly modalRef!: InstanceType<typeof BaseModal>
    @Ref readonly stageRef!: HTMLDivElement
    @Ref readonly canvasRef!: HTMLCanvasElement

    running = false
    gameOver = false
    ducking = false
    score = 0
    highScore = 0
    speedRatio = '1.0'

    private palette!: ReturnType<typeof runnerPalette>
    private themeObserver?: MutationObserver
    private rafId = 0
    private lastTime = 0
    private distance = 0
    private speed = 340
    private runnerY = GROUND_Y - RUNNER_H
    private runnerVy = 0
    private grounded = true
    private stridePhase = 0
    private spawnTimer = 0.75
    private groundOffset = 0
    private obstacles: Obstacle[] = []
    private particles: DustParticle[] = []
    private speedLines: SpeedLine[] = []

    get formattedScore() {
        return String(Math.floor(this.score)).padStart(5, '0')
    }

    get formattedHighScore() {
        return String(Math.floor(this.highScore)).padStart(5, '0')
    }

    async mounted() {
        const saved = withLocalStorage(storage => Number(storage.getItem(HI_KEY) || '0'))
        if (saved && Number.isFinite(saved) && saved > 0) {
            this.highScore = Math.floor(saved)
        }
        this.modalRef.open()
        await this.$nextTick()
        if (!this.stageRef) {
            return
        }
        // 仅读取初始调色板和主题变化，避免在每一帧查询 CSS。
        this.palette = runnerPalette(this.canvasRef)
        this.themeObserver = new MutationObserver(() => {
            this.palette = runnerPalette(this.canvasRef)
            if (this.gameOver) {
                this.drawFrame()
            }
        })
        this.themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
        this.startGame(true)
    }

    unmounted() {
        this.themeObserver?.disconnect()
        cancelAnimationFrame(this.rafId)
    }

    startGame(initialJump = false) {
        cancelAnimationFrame(this.rafId)
        // 点击重玩时按钮将被移除，先将焦点交回游戏区。
        this.stageRef.focus({ preventScroll: true })
        this.running = true
        this.gameOver = false
        this.score = 0
        this.distance = 0
        this.speed = 340
        this.speedRatio = '1.0'
        this.runnerY = GROUND_Y - RUNNER_H
        this.runnerVy = 0
        this.grounded = true
        this.ducking = false
        this.stridePhase = 0
        this.spawnTimer = 0.7
        this.groundOffset = 0
        this.obstacles = []
        this.particles = []
        this.speedLines = []
        if (initialJump) {
            this.jump()
        }
        this.lastTime = performance.now()
        this.drawFrame()
        this.rafId = requestAnimationFrame(now => this.tick(now))
    }

    jump() {
        if (this.gameOver) {
            this.startGame(true)
            return
        }
        if (!this.grounded) {
            return
        }
        this.grounded = false
        this.ducking = false
        this.runnerVy = JUMP_VY
        this.emitDust(RUNNER_X + 16, GROUND_Y, 6)
    }

    handleCanvasAction() {
        this.jump()
    }

    onKeyDown(event: KeyboardEvent) {
        if (event.defaultPrevented || event.isComposing || event.ctrlKey || event.altKey || event.metaKey || event.shiftKey) {
            return
        }
        if (event.code === 'Space' || event.key === ' ' || event.key === 'ArrowUp' || event.key === 'w' || event.key === 'W') {
            event.preventDefault()
            if (event.repeat) {
                return
            }
            this.jump()
            return
        }
        if (event.key === 'ArrowDown' || event.key === 's' || event.key === 'S') {
            event.preventDefault()
            this.ducking = true
            return
        }
        if (this.gameOver && event.key === 'Enter') {
            event.preventDefault()
            this.startGame(true)
        }
    }

    onKeyUp(event: KeyboardEvent) {
        if (event.key === 'ArrowDown' || event.key === 's' || event.key === 'S') {
            this.ducking = false
        }
    }

    private emitDust(x: number, y: number, count: number) {
        for (let i = 0; i < count; i++) {
            this.particles.push({
                x: x + (Math.random() - 0.5) * 14,
                y: y - Math.random() * 4,
                vx: -60 - Math.random() * 110,
                vy: -25 - Math.random() * 75,
                life: 0,
                maxLife: 0.25 + Math.random() * 0.22,
                size: 2 + Math.random() * 2.5
            })
        }
    }

    private spawnObstacle() {
        const allowDrone = this.score > 140 && Math.random() < 0.28
        if (allowDrone) {
            const high = Math.random() < 0.55
            this.obstacles.push({
                x: STAGE_W + 24,
                w: 32,
                h: 16,
                y: high ? GROUND_Y - 46 : GROUND_Y - 26,
                kind: 'drone'
            })
            return
        }
        const isRack = Math.random() < 0.45
        const h = isRack ? 36 + Math.floor(Math.random() * 12) : 24 + Math.floor(Math.random() * 10)
        const w = isRack ? 20 : 24 + Math.floor(Math.random() * 12)
        this.obstacles.push({
            x: STAGE_W + 24,
            w,
            h,
            y: GROUND_Y - h,
            kind: isRack ? 'rack' : 'crate'
        })
    }

    private tick(now: number) {
        // 第一帧的时间戳可能早于 startGame 中的 performance.now()。
        const dt = Math.max(0, Math.min((now - this.lastTime) / 1000, 0.05))
        this.lastTime = now

        if (this.running && !this.gameOver) {
            this.update(dt)
        }
        this.drawFrame()

        if (this.running && !this.gameOver) {
            this.rafId = requestAnimationFrame(ts => this.tick(ts))
        }
    }

    private update(dt: number) {
        // 随奔跑距离平滑加速，进入「狂奔」节奏
        this.speed = Math.min(760, this.speed + dt * 15)
        this.speedRatio = (this.speed / 340).toFixed(1)
        this.distance += this.speed * dt
        this.score = this.distance / 26
        this.groundOffset = (this.groundOffset + this.speed * dt) % 28
        this.stridePhase += dt * (this.speed / 24)

        // 垂直跳跃与快速落地物理
        const targetHeight = this.ducking && this.grounded ? 20 : RUNNER_H
        if (!this.grounded) {
            const g = this.ducking ? FAST_FALL_G : GRAVITY
            this.runnerVy += g * dt
            this.runnerY += this.runnerVy * dt
            if (this.runnerY >= GROUND_Y - targetHeight) {
                this.runnerY = GROUND_Y - targetHeight
                this.runnerVy = 0
                this.grounded = true
                this.emitDust(RUNNER_X + 20, GROUND_Y, 5)
            }
        } else {
            this.runnerY = GROUND_Y - targetHeight
            if (Math.random() < dt * (this.speed / 28)) {
                this.emitDust(RUNNER_X + 8, GROUND_Y, 1)
            }
        }

        // 速度线
        if (this.speed > 410 && Math.random() < dt * 8) {
            this.speedLines.push({
                x: STAGE_W + 10,
                y: 26 + Math.random() * (GROUND_Y - 52),
                len: 22 + Math.random() * 34,
                alpha: 0.14 + Math.random() * 0.16
            })
        }
        for (const line of this.speedLines) {
            line.x -= this.speed * 1.45 * dt
        }
        this.speedLines = this.speedLines.filter(line => line.x + line.len > 0)

        // 尘埃粒子
        for (const p of this.particles) {
            p.life += dt
            p.x += p.vx * dt
            p.y += p.vy * dt
            p.vy += 220 * dt
        }
        this.particles = this.particles.filter(p => p.life < p.maxLife)

        // 障碍物生成与移动
        this.spawnTimer -= dt
        if (this.spawnTimer <= 0) {
            this.spawnObstacle()
            const minGap = Math.max(0.52, 1.05 - (this.speed - 340) / 800)
            this.spawnTimer = minGap + Math.random() * 0.65
        }
        for (const obs of this.obstacles) {
            obs.x -= this.speed * dt
        }
        this.obstacles = this.obstacles.filter(obs => obs.x + obs.w > -20)

        // 碰撞检测（保留友好判定边距）
        const hitX = RUNNER_X + 7
        const hitW = RUNNER_W - 14
        const hitY = this.runnerY + 4
        const hitH = targetHeight - 6
        for (const obs of this.obstacles) {
            if (
                hitX < obs.x + obs.w - 3 &&
                hitX + hitW > obs.x + 3 &&
                hitY < obs.y + obs.h - 3 &&
                hitY + hitH > obs.y + 3
            ) {
                this.finishRun()
                break
            }
        }
    }

    private finishRun() {
        this.gameOver = true
        this.running = false
        const finalScore = Math.floor(this.score)
        if (finalScore > this.highScore) {
            this.highScore = finalScore
            withLocalStorage(storage => storage.setItem(HI_KEY, String(finalScore)))
        }
    }

    private drawFrame() {
        const canvas = this.canvasRef
        if (!canvas) {
            return
        }
        const ctx = canvas.getContext('2d')
        if (!ctx) {
            return
        }
        const dpr = window.devicePixelRatio || 1
        const width = Math.round(STAGE_W * dpr)
        const height = Math.round(STAGE_H * dpr)
        if (canvas.width !== width || canvas.height !== height) {
            canvas.width = width
            canvas.height = height
        }
        ctx.save()
        ctx.scale(width / STAGE_W, height / STAGE_H)
        ctx.clearRect(0, 0, STAGE_W, STAGE_H)

        // 狂奔风速线
        ctx.lineWidth = 1.5
        ctx.strokeStyle = this.palette.streak
        for (const line of this.speedLines) {
            ctx.globalAlpha = line.alpha
            ctx.beginPath()
            ctx.moveTo(line.x, line.y)
            ctx.lineTo(line.x + line.len, line.y)
            ctx.stroke()
        }
        ctx.globalAlpha = 1

        // 地平线与滚动刻度
        ctx.strokeStyle = this.palette.ground
        ctx.lineWidth = 1.5
        ctx.beginPath()
        ctx.moveTo(16, GROUND_Y)
        ctx.lineTo(STAGE_W - 16, GROUND_Y)
        ctx.stroke()

        ctx.fillStyle = this.palette.tick
        for (let gx = 16 - this.groundOffset; gx < STAGE_W - 16; gx += 28) {
            if (gx > 16) {
                ctx.fillRect(gx, GROUND_Y + 5, 8, 1.5)
                ctx.fillRect(gx + 14, GROUND_Y + 10, 4, 1.5)
            }
        }

        // 尘埃粒子
        ctx.fillStyle = this.palette.dust
        for (const p of this.particles) {
            const alpha = 1 - p.life / p.maxLife
            ctx.globalAlpha = Math.max(0, alpha)
            ctx.beginPath()
            ctx.arc(p.x, p.y, p.size, 0, Math.PI * 2)
            ctx.fill()
        }
        ctx.globalAlpha = 1

        // 障碍物
        for (const obs of this.obstacles) {
            this.drawObstacle(ctx, obs)
        }

        // 狂奔的彩色 iSrvd 主角
        this.drawRunner(ctx)

        ctx.restore()
    }

    private drawObstacle(ctx: CanvasRenderingContext2D, obs: Obstacle) {
        if (obs.kind === 'drone') {
            ctx.fillStyle = this.palette.drone
            ctx.beginPath()
            ctx.roundRect(obs.x, obs.y + 4, obs.w, obs.h - 4, 5)
            ctx.fill()
            ctx.fillStyle = this.palette.window
            ctx.fillRect(obs.x + 6, obs.y + 8, 7, 3)
            // 旋翼
            const flap = Math.sin(this.stridePhase * 2) * 3
            ctx.strokeStyle = this.palette.rotor
            ctx.lineWidth = 1.5
            ctx.beginPath()
            ctx.moveTo(obs.x + 4, obs.y + 2 + flap * 0.4)
            ctx.lineTo(obs.x + obs.w - 4, obs.y + 2 - flap * 0.4)
            ctx.stroke()
            return
        }

        if (obs.kind === 'rack') {
            ctx.fillStyle = this.palette.rack
            ctx.beginPath()
            ctx.roundRect(obs.x, obs.y, obs.w, obs.h, 4)
            ctx.fill()
            ctx.fillStyle = this.palette.led
            for (let sy = obs.y + 6; sy < obs.y + obs.h - 6; sy += 8) {
                ctx.fillRect(obs.x + 4, sy, obs.w - 8, 2.5)
            }
            return
        }

        // 容器方块障碍
        ctx.fillStyle = this.palette.crate
        ctx.beginPath()
        ctx.roundRect(obs.x, obs.y, obs.w, obs.h, 4)
        ctx.fill()
        ctx.fillStyle = this.palette.stripe
        ctx.fillRect(obs.x + 4, obs.y + 4, obs.w - 8, 3)
        ctx.fillRect(obs.x + 4, obs.y + 10, obs.w - 8, 3)
    }

    private drawRunner(ctx: CanvasRenderingContext2D) {
        const duck = this.ducking && this.grounded
        const h = duck ? 20 : RUNNER_H
        const bob = this.grounded && !this.gameOver ? Math.abs(Math.sin(this.stridePhase)) * -2.2 : 0
        const tilt = this.grounded ? (this.speed - 340) / 3600 : Math.max(-0.18, Math.min(0.18, this.runnerVy / 2800))

        ctx.save()
        ctx.translate(RUNNER_X + RUNNER_W / 2, this.runnerY + h / 2 + bob)
        ctx.rotate(tilt)

        const x0 = -RUNNER_W / 2
        const y0 = -h / 2

        // 奔跑双腿
        const swing = this.grounded && !this.gameOver ? Math.sin(this.stridePhase * 1.4) * 7 : 3
        ctx.strokeStyle = this.palette.leg
        ctx.lineWidth = 2.4
        ctx.lineCap = 'round'
        ctx.beginPath()
        ctx.moveTo(-10, h / 2 - 4)
        ctx.lineTo(-10 + swing, h / 2 + 4)
        ctx.moveTo(10, h / 2 - 4)
        ctx.lineTo(10 - swing, h / 2 + 4)
        ctx.stroke()

        // 彩色 |>isrvd 主体
        const barGrad = ctx.createLinearGradient(x0, y0, x0 + 6, y0 + h)
        barGrad.addColorStop(0, '#06b6d4')
        barGrad.addColorStop(0.5, '#3b82f6')
        barGrad.addColorStop(1, '#a855f7')
        ctx.strokeStyle = barGrad
        ctx.lineWidth = 3
        ctx.beginPath()
        ctx.moveTo(x0 + 3, y0 + 4)
        ctx.lineTo(x0 + 3, y0 + h - 7)
        ctx.stroke()

        const chevGrad = ctx.createLinearGradient(x0 + 9, y0 + 4, x0 + 9, y0 + h - 7)
        chevGrad.addColorStop(0, '#f97316')
        chevGrad.addColorStop(1, '#ec4899')
        ctx.strokeStyle = chevGrad
        ctx.lineWidth = 3.2
        ctx.lineJoin = 'round'
        ctx.beginPath()
        ctx.moveTo(x0 + 9, y0 + 5)
        ctx.lineTo(x0 + 16, y0 + (h - 3) / 2)
        ctx.lineTo(x0 + 9, y0 + h - 8)
        ctx.stroke()

        const wordGrad = ctx.createLinearGradient(x0 + 19, y0, x0 + RUNNER_W, y0 + h)
        wordGrad.addColorStop(0, '#06b6d4')
        wordGrad.addColorStop(0.45, '#3b82f6')
        wordGrad.addColorStop(1, '#a855f7')
        ctx.fillStyle = wordGrad
        ctx.font = duck ? '700 13px system-ui, -apple-system, sans-serif' : '700 15px system-ui, -apple-system, sans-serif'
        ctx.textBaseline = 'middle'
        ctx.fillText('isrvd', x0 + 20, y0 + (h - 3) / 2 + 1)

        ctx.restore()
    }
}

export default toNative(LoginRunner)
</script>

<template>
  <BaseModal
    ref="modalRef"
    :title="$t('iSrvd 跑酷')"
    :show-confirm="false"
    max-width-class="login-runner-panel"
    body-class="overflow-y-auto p-4 sm:p-5"
    @cancel="$emit('close')"
  >
    <template #header-actions>
      <span class="text-xs tabular-nums text-slate-500">{{ $t('速度 {0}×', speedRatio) }}</span>
    </template>

    <div class="mb-3 flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-sm tabular-nums">
      <span class="font-semibold text-slate-700">{{ $t('得分 {0}', formattedScore) }}</span>
      <span class="text-slate-500">{{ $t('最高分 {0}', formattedHighScore) }}</span>
    </div>
    <div
      ref="stageRef"
      class="login-runner-stage"
      tabindex="0"
      role="group"
      :aria-label="$t('iSrvd 跑酷')"
      aria-describedby="runner-controls"
      @keydown.self="onKeyDown"
      @keyup.self="onKeyUp"
      @blur="ducking = false"
      @click="handleCanvasAction"
    >
      <canvas ref="canvasRef" class="login-runner-canvas"></canvas>
      <div v-if="gameOver" class="login-runner-over">
        <p role="status" class="text-sm font-semibold text-slate-700">{{ $t('游戏结束') }}</p>
        <button type="button" class="btn btn-primary btn-sm mt-2" @click.stop="startGame(true)">
          <i class="fas fa-rotate-right text-xs" aria-hidden="true"></i>
          {{ $t('再玩一次') }}
        </button>
      </div>
    </div>

    <template #footer-note>
      <div id="runner-controls" class="login-runner-hints">
        <span><kbd class="login-kbd">{{ $t('空格键') }}</kbd> / <kbd class="login-kbd">↑</kbd> / <kbd class="login-kbd">W</kbd> {{ $t('跳跃') }}</span>
        <span><kbd class="login-kbd">↓</kbd> / <kbd class="login-kbd">S</kbd> {{ $t('下蹲或快速落地') }}</span>
        <span><kbd class="login-kbd">Esc</kbd> {{ $t('关闭') }}</span>
      </div>
    </template>
    <template #cancel-text>{{ $t('关闭') }}</template>
  </BaseModal>
</template>
