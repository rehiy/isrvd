import { useLocaleStore } from '@/stores'

import api from '@/service/api'
import { absUrl } from '@/service/client'

const MAX_LOG_LENGTH = 300000

export class LogStream {
    content = ''
    truncated = false
    tail = '100'
    private source: EventSource | null = null

    get active() {
        return this.source !== null
    }

    setTail(tail: string, start: () => void) {
        this.tail = tail
        if (this.active) {
            start()
        }
    }

    toggle(start: () => void) {
        if (this.active) {
            this.stop()
        } else {
            start()
        }
    }

    start(path: string, token: string, onError: (message: string) => void) {
        this.stop()
        this.content = ''
        this.truncated = false
        const locale = useLocaleStore()
        const params = new URLSearchParams({ token, tail: this.tail, lang: locale.locale })
        const source = new EventSource(absUrl(`${path}?${params.toString()}`))
        this.source = source
        const fail = (message?: string) => {
            this.stop()
            onError(message || locale.t('实时日志连接失败'))
        }
        let opened = false
        source.addEventListener('open', () => {
            opened = true
        })
        source.onmessage = event => {
            if (this.source !== source) {
                return
            }
            let chunk: unknown
            try {
                chunk = JSON.parse(event.data)
            } catch {
                // 非 JSON 数据不属于日志分块。
            }
            if (typeof chunk === 'string') {
                this.append(chunk)
            } else {
                fail()
            }
        }
        source.addEventListener('end', () => {
            if (this.source === source) {
                this.stop()
            }
        })
        source.addEventListener('error', event => {
            if (this.source !== source) {
                return
            }
            const message = (event as MessageEvent<string | undefined>).data
            if (!opened && message === undefined) {
                // EventSource 不提供 HTTP 状态；由常规请求拦截器确认会话。
                void api.accountRouteList(true).catch(() => {})
            }
            fail(message)
        })
    }

    stop() {
        const source = this.source
        this.source = null
        source?.close()
    }

    private append(chunk: string) {
        const content = this.content + chunk
        let start = content.length - MAX_LOG_LENGTH
        if (start <= 0) {
            this.content = content
            return
        }
        // 预定切点落在代理对中间时，丢弃整个字符而不超出上限。
        const before = content.charCodeAt(start - 1)
        const after = content.charCodeAt(start)
        if (before >= 0xD800 && before <= 0xDBFF && after >= 0xDC00 && after <= 0xDFFF) {
            start++
        }
        this.truncated = true
        this.content = content.slice(start)
    }
}
