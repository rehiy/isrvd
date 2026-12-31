// 全局自动刷新间隔（毫秒），所有轮询定时器统一使用此常量
export const POLL_INTERVAL = 5000

/**
 * 解析 host:port 字符串，正确处理 IPv6 字面量地址。
 *
 * 规则（遵循 RFC 3986）：
 *   [::1]:8080   -> { host: '::1',       port: '8080' }
 *   ::1          -> { host: '::1',       port: ''     }  (裸 IPv6，无端口)
 *   127.0.0.1:80 -> { host: '127.0.0.1', port: '80'  }
 *   hostname:80  -> { host: 'hostname',  port: '80'   }
 *   hostname     -> { host: 'hostname',  port: ''     }
 */
export function parseHostPort(value: string): { host: string; port: string } {
    const s = value.trim()
    if (!s) {
        return { host: '', port: '' }
    }

    if (s.startsWith('[')) {
        const close = s.indexOf(']')
        if (close === -1) {
            return { host: s, port: '' }
        }
        const host = s.slice(1, close)
        const rest = s.slice(close + 1)
        const port = rest.startsWith(':') ? rest.slice(1) : ''
        return { host, port }
    }

    const colonCount = (s.match(/:/g) ?? []).length
    if (colonCount > 1) {
        return { host: s, port: '' }
    }

    const idx = s.lastIndexOf(':')
    if (idx <= 0) {
        return { host: s, port: '' }
    }
    return { host: s.slice(0, idx), port: s.slice(idx + 1) }
}

// 拼接主机和端口，IPv6 地址自动加方括号。
export function formatHostPort(host: string, port = ''): string {
    const value = host.trim()
    const service = port.trim()
    if (!service || !value) {
        return value
    }
    const literal = value.startsWith('[') && value.endsWith(']') ? value.slice(1, -1) : value
    return `${literal.includes(':') ? `[${literal}]` : literal}:${service}`
}

// 判断文本是否为 1 到 65535 的整数端口。
export function isValidPort(value: string): boolean {
    const port = Number(value)
    return /^\d+$/.test(value.trim()) && port >= 1 && port <= 65535
}

// 将字节数格式化为带单位的文本。
export const formatFileSize = (bytes: number): string => {
    if (bytes === 0) {
        return '0 B'
    }
    const k = 1024
    const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
    const i = Math.floor(Math.log(bytes) / Math.log(k))
    return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}

/** 当前界面使用的语言标签，跟随语言切换器写入的 <html lang>。 */
export const displayLocale = (): string =>
    typeof document === 'undefined' ? 'zh-CN' : document.documentElement.lang || 'zh-CN'

// 按界面语言格式化日期时间
export const formatLocalDateTime = (date: Date, options?: Intl.DateTimeFormatOptions): string =>
    date.toLocaleString(displayLocale(), options)

// 按当前语言格式化时间字符串。
export const formatTime = (timeString?: string): string => {
    if (!timeString) {
        return '-'
    }
    const date = new Date(timeString)
    return date.toLocaleDateString(displayLocale()) + ' ' + date.toLocaleTimeString(displayLocale(), { hour12: false })
}

// 将 Unix 秒级时间戳格式化为日期和时间。
export const formatUnixTime = (ts: number): string => {
    return formatLocalDateTime(new Date(ts * 1000), { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })
}

// 将 Unix 秒级时间戳格式化为本地时间，空值显示为 -。
export const formatUnixDateTime = (ts?: number): string => {
    return ts ? formatLocalDateTime(new Date(ts * 1000)) : '-'
}

// 按字符串分配的颜色
const STRING_COLORS = [
    '#0ea5e9', '#6366f1', '#10b981', '#f59e0b', '#ef4444',
    '#8b5cf6', '#ec4899', '#14b8a6', '#f97316', '#06b6d4',
    '#84cc16', '#e11d48', '#a855f7', '#3b82f6', '#d946ef'
]

// 由文本稳定映射到一种颜色，相同文本颜色一致。
export const stringColor = (value: string): string => {
    let hash = 0
    for (let i = 0; i < value.length; i++) {
        hash = ((hash << 5) - hash + value.charCodeAt(i)) | 0
    }
    return STRING_COLORS[Math.abs(hash) % STRING_COLORS.length]
}

// 将 #RRGGBB 颜色转换为带透明度的 rgba。
export const hexToRgba = (hex: string, alpha: number): string => {
    const r = parseInt(hex.slice(1, 3), 16)
    const g = parseInt(hex.slice(3, 5), 16)
    const b = parseInt(hex.slice(5, 7), 16)
    return `rgba(${r},${g},${b},${alpha})`
}

/**
 * 拼接路径，自动处理末尾多余的斜杠
 * joinPath('/foo/', 'bar') -> '/foo/bar'
 */
export const joinPath = (...parts: string[]): string => {
    return parts.reduce((acc, part) => acc.replace(/\/+$/, '') + '/' + part.replace(/^\/+/, ''))
}
