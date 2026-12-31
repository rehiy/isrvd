import axios, { AxiosRequestConfig, AxiosResponse, InternalAxiosRequestConfig } from 'axios'

import { useLocaleStore } from '@/stores/locale'

export interface APIResponse<T = unknown> {
    success: boolean
    message?: string
    payload?: T
}

type RequestPolicy = {
    inlineErrors?: boolean
    silentError?: (error: unknown) => boolean
}

type APIRequestConfig = AxiosRequestConfig & RequestPolicy

// 响应拦截器已将 AxiosResponse 解包为 APIResponse。
interface HttpClient {
    get<T = unknown>(url: string, config?: APIRequestConfig): Promise<APIResponse<T>>
    post<T = unknown>(url: string, data?: unknown, config?: APIRequestConfig): Promise<APIResponse<T>>
    put<T = unknown>(url: string, data?: unknown, config?: APIRequestConfig): Promise<APIResponse<T>>
    patch<T = unknown>(url: string, data?: unknown, config?: APIRequestConfig): Promise<APIResponse<T>>
    delete<T = unknown>(url: string, config?: APIRequestConfig): Promise<APIResponse<T>>
}

// Blob 请求由独立拦截器直接解包为 Blob。
interface HttpBlobClient {
    get(url: string, config?: AxiosRequestConfig): Promise<Blob>
    post(url: string, data?: unknown, config?: AxiosRequestConfig): Promise<Blob>
}

type NotificationType = 'success' | 'error' | 'warning' | 'info'

// API 使用相对 baseURL，业务接口只传模块路径
const axiosInstance = axios.create({ baseURL: 'api/' })
// 用于下载文件，直接返回二进制内容
const axiosBlobInstance = axios.create({ baseURL: 'api/' })

/**
 * 将 api/ 相对路径转换为绝对 HTTP/HTTPS URL
 * 兼容部署在 / 或 /xxx/ 子路径下的场景
 * 用于下载链接、OIDC 跳转、SSE（EventSource）等需要绝对 URL 的场景
 */
export const absUrl = (path: string): string =>
    new URL('api/' + path.replace(/^\/+/, ''), window.location.href).toString()

/**
 * 将 api/ 相对路径转换为 WebSocket 绝对 URL
 * 兼容部署在 / 或 /xxx/ 子路径下的场景
 *
 * 浏览器的 WebSocket 无法自定义请求头，界面语言通过 lang 查询参数告知服务端，
 * 终端里服务端直接输出的提示文案才能与界面语言一致。
 */
export const wsUrl = (path: string): string => {
    const url = new URL(absUrl(path))
    url.searchParams.set('lang', useLocaleStore().locale)
    return url.toString().replace(/^https?:/, m => m === 'https:' ? 'wss:' : 'ws:')
}

// 类型断言反映响应拦截器解包后的实际返回值。
export const http = axiosInstance as unknown as HttpClient

// 以准确的返回类型导出下载实例
export const httpBlob = axiosBlobInstance as unknown as HttpBlobClient

// 拦截器已处理的请求错误（含已弹提示与 inlineErrors/silentError 静默错误），全局兜底（main.ts）据此静默，其余错误照常抛出。
const notifiedErrors = new WeakSet<object>()

// 判断错误是否已提示或已取消，调用方无需再提示
export const isHandledRequestError = (error: unknown): boolean =>
    axios.isCancel(error) || (typeof error === 'object' && error !== null && notifiedErrors.has(error))

// 创建请求拦截器，统一处理鉴权、会话失效和错误提示。
export const interceptors = (
    state: { token: string | null; sessionVersion: number },
    actions: { showNotification: (type: NotificationType, message: string) => void; clearAuth: () => void }
) => {
    // 提示文案以中文为 key，其他语言取 locales/messages/<code>.ts 的译文
    const t = (key: string): string => useLocaleStore().t(key)

    const requestSessions = new WeakMap<InternalAxiosRequestConfig, number>()

    const checkSession = (config?: InternalAxiosRequestConfig) => {
        const session = config && requestSessions.get(config)
        if (session !== undefined && session !== state.sessionVersion) {
            throw new axios.CanceledError()
        }
        return session !== undefined
    }

    const attachAuth = (config: InternalAxiosRequestConfig) => {
        requestSessions.set(config, state.sessionVersion)
        if (state.token) {
            config.headers['Authorization'] = state.token
        }
        // 服务端按该头选择响应文案的语言
        config.headers['Accept-Language'] = useLocaleStore().locale
        return config
    }

    const handleError = async (error: unknown, isBlob = false) => {
        if (axios.isCancel(error)) {
            throw error
        }
        if (typeof error === 'object' && error !== null) {
            notifiedErrors.add(error)
        }
        if (!axios.isAxiosError<APIResponse | Blob>(error)) {
            actions.showNotification('error', t('发生未知错误'))
            throw error
        }
        const tracked = checkSession(error.config)
        const config = error.config as (InternalAxiosRequestConfig & RequestPolicy) | undefined
        const status = error.response?.status
        const path = config?.url?.split('?', 1)[0]?.replace(/^\/+/, '')
        const isLoginRequest = path === 'account/login' || path === 'account/oidc/exchange' || path?.startsWith('account/passkey/login/')
        const sessionExpired = status === 401 && !isLoginRequest
        const silent = config?.inlineErrors || config?.silentError?.(error)
        if (silent) {
            if (sessionExpired && tracked) {
                actions.clearAuth()
            }
            throw error
        }
        let message = ''
        const data = error.response?.data
        if (data instanceof Blob) {
            try {
                message = (JSON.parse(await data.text()) as APIResponse).message || ''
            } catch {
                /* 非 JSON 下载错误使用状态码兜底 */
            }
            checkSession(error.config)
        } else {
            message = data?.message || ''
        }

        if (sessionExpired) {
            if (tracked) {
                actions.showNotification('error', message || t('登录已过期，请重新登录'))
                actions.clearAuth()
            }
        } else if (error.response) {
            const prefix = isBlob ? t('下载失败') : t('请求失败')
            actions.showNotification('error', message || `${prefix}: ${error.response.status}`)
        } else if (error.request) {
            actions.showNotification('error', t('网络连接失败，请检查网络'))
        } else {
            actions.showNotification('error', t('发生未知错误'))
        }
        throw error
    }

    const detach = [[axiosInstance, false], [axiosBlobInstance, true]] as const
    const remove = detach.map(([instance, isBlob]) => {
        const requestID = instance.interceptors.request.use(attachAuth, undefined, { synchronous: true })
        const responseID = instance.interceptors.response.use(
            ({ config, status, data }: AxiosResponse) => {
                checkSession(config)
                if (!isBlob && config.method?.toLowerCase() !== 'get' && status !== 200 && data?.message) {
                    actions.showNotification(data.success ? 'success' : 'error', data.message)
                }
                return data
            },
            (error: unknown) => handleError(error, isBlob)
        )
        return () => {
            instance.interceptors.request.eject(requestID)
            instance.interceptors.response.eject(responseID)
        }
    })
    return () => {
        for (const unregister of remove) {
            unregister()
        }
    }
}
