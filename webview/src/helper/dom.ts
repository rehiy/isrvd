// 访问浏览器存储；存储被禁用或空间不足时返回 undefined。
const withStorage = <T>(key: 'localStorage' | 'sessionStorage', access: (storage: Storage) => T): T | undefined => {
    try {
        return access(window[key])
    } catch (error) {
        if (!(error instanceof DOMException) || !['SecurityError', 'QuotaExceededError'].includes(error.name)) {
            throw error
        }
        return undefined
    }
}

// 访问 localStorage，浏览器禁用时返回 undefined
export const withLocalStorage = <T>(access: (storage: Storage) => T): T | undefined =>
    withStorage('localStorage', access)

// 访问 sessionStorage，浏览器禁用时返回 undefined
export const withSessionStorage = <T>(access: (storage: Storage) => T): T | undefined =>
    withStorage('sessionStorage', access)

type SearchInputRef = HTMLInputElement | HTMLInputElement[] | null | undefined

// 判断元素是否可输入文本。
const isEditableElement = (el: Element | null): boolean => {
    if (!el) {
        return false
    }
    if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) {
        return true
    }
    return el instanceof HTMLElement && el.isContentEditable
}

// 从 ref 中取出搜索框，兼容 v-for 产生的数组。
const resolveSearchInput = (inputRef: SearchInputRef): HTMLInputElement | null => {
    if (!inputRef) {
        return null
    }
    if (Array.isArray(inputRef)) {
        return inputRef.find((el: HTMLInputElement) => el && el.offsetParent !== null) || null
    }
    return inputRef
}

// 在页面空白区域直接键入时，将输入重定向到搜索框。
export const bindTypeToSearchFocus = (getInput: () => SearchInputRef): (() => void) => {
    const handleKeydown = (event: KeyboardEvent) => {
        if (event.defaultPrevented || event.isComposing) {
            return
        }
        if (event.ctrlKey || event.metaKey || event.altKey) {
            return
        }
        const isPrintable = event.key.length === 1 && event.key.trim() !== ''
        const isDeleteKey = event.key === 'Backspace' || event.key === 'Delete'
        if (!isPrintable && !isDeleteKey) {
            return
        }
        if (document.querySelector('.modal-card')) {
            return
        }
        if (isEditableElement(document.activeElement)) {
            return
        }

        const input = resolveSearchInput(getInput())
        if (!input || input.disabled || input.readOnly) {
            return
        }

        event.preventDefault()
        let nextValue = input.value
        if (isPrintable) {
            nextValue = `${input.value}${event.key}`
        } else if (event.key === 'Backspace') {
            nextValue = input.value.slice(0, -1)
        } else if (event.key === 'Delete') {
            nextValue = ''
        }

        input.focus()
        input.value = nextValue
        input.dispatchEvent(new Event('input', { bubbles: true }))
        const cursor = nextValue.length
        input.setSelectionRange(cursor, cursor)
        requestAnimationFrame(() => input.focus())
    }

    window.addEventListener('keydown', handleKeydown)
    return () => window.removeEventListener('keydown', handleKeydown)
}

// 用临时文本框和 execCommand 复制，供剪贴板 API 不可用时使用。
const copyWithSelection = (text: string, container: Element): boolean => {
    if (!container.isConnected || typeof document.execCommand !== 'function') {
        return false
    }

    const previousFocus = document.activeElement
    const el = document.createElement('textarea')
    el.value = text
    el.readOnly = true
    el.tabIndex = -1
    el.style.cssText = 'position:fixed;top:0;left:0;opacity:0;pointer-events:none'
    container.appendChild(el)
    try {
        el.focus({ preventScroll: true })
        el.setSelectionRange(0, el.value.length)
        return document.execCommand('copy')
    } catch {
        return false
    } finally {
        el.remove()
        if (previousFocus instanceof HTMLElement && previousFocus.isConnected) {
            previousFocus.focus({ preventScroll: true })
        }
    }
}

/**
 * 复制文本到剪贴板，Clipboard API 不可用或被拒绝时尝试 execCommand。
 * 传入触发元素可使备用输入框留在弹窗的焦点范围内；shouldFallback 用于跳过已过期的请求。
 */
export const copyToClipboard = async (text: string, source?: EventTarget | null, shouldFallback?: () => boolean): Promise<boolean> => {
    const origin = source instanceof Element ? source : document.activeElement
    const container = origin?.closest('[role="dialog"][aria-modal="true"]') ?? document.body
    try {
        if (navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(text)
            return true
        }
    } catch {
        // Safari 可能提供 Clipboard API，但拒绝写入。
    }
    return (shouldFallback?.() ?? true) && copyWithSelection(text, container)
}
