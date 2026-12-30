import { defineStore } from 'pinia'
import { ref, reactive } from 'vue'

// ─── 类型定义 ───

const NOTIFICATION_CLOSE_DELAY = 5000
const NOTIFICATION_REPEAT_CLOSE_DELAY = 10000

interface Notification {
    id: number
    type: string
    message: string
    count: number
    timer: ReturnType<typeof setTimeout>
}

export interface ConfirmOptions {
    title?: string
    message?: string
    icon?: string
    iconColor?: string
    confirmText?: string
    danger?: boolean
    showIrreversibleWarning?: boolean
    onConfirm?: (() => void | Promise<void>) | null
}

export const useUIStore = defineStore('ui', () => {
    // ─── 状态定义 ───

    const notifications = ref<Notification[]>([])
    const confirm = reactive({
        show: false,
        title: '',
        message: '',
        icon: '',
        iconColor: 'blue',
        confirmText: '确认',
        danger: false,
        showIrreversibleWarning: false,
        loading: false,
        onConfirm: null as (() => void | Promise<void>) | null
    })
    let confirmVersion = 0

    // ─── Notification 操作 ───

    function showNotification(type: string, message: string) {
        if (!message) {
            return
        }
        const existing = notifications.value.find(n => n.type === type && n.message === message)
        if (existing) {
            clearTimeout(existing.timer)
            existing.count++
            existing.timer = setTimeout(() => clearNotification(existing.id), NOTIFICATION_REPEAT_CLOSE_DELAY)
            return
        }
        const id = Date.now() + Math.random()
        const timer = setTimeout(() => clearNotification(id), NOTIFICATION_CLOSE_DELAY)
        notifications.value.push({ id, type, message, count: 1, timer })
    }

    function clearNotification(id: number) {
        const idx = notifications.value.findIndex(n => n.id === id)
        if (idx !== -1) {
            clearTimeout(notifications.value[idx].timer)
            notifications.value.splice(idx, 1)
        }
    }

    // ─── Confirm 操作 ───

    function showConfirm(options: ConfirmOptions) {
        confirmVersion++
        Object.assign(confirm, {
            show: true,
            title: options.title || '确认操作',
            message: options.message || '',
            icon: options.icon || 'fa-question-circle',
            iconColor: options.iconColor || 'blue',
            confirmText: options.confirmText || '确认',
            danger: options.danger || false,
            showIrreversibleWarning: options.danger || options.showIrreversibleWarning || false,
            loading: false,
            onConfirm: options.onConfirm || null
        })
    }

    function closeConfirm() {
        confirm.show = false
        confirm.loading = false
        confirm.onConfirm = null
    }

    async function handleConfirm() {
        if (confirm.loading || !confirm.show) {
            return
        }
        if (!confirm.onConfirm) {
            return closeConfirm()
        }
        const version = confirmVersion
        confirm.loading = true
        try {
            await confirm.onConfirm()
        } finally {
            if (version === confirmVersion) {
                closeConfirm()
            }
        }
    }

    return {
        // 状态
        notifications,
        confirm,
        // 操作
        showNotification,
        clearNotification,
        showConfirm,
        closeConfirm,
        handleConfirm
    }
})
