import { withSessionStorage } from '@/helper/dom'
import { nodeLocation, nodePath } from '@/helper/node'

// 保存登录后返回地址的键
const OIDC_RETURN_KEY = 'isrvd-oidc-return'
// 返回地址的有效期
const OIDC_RETURN_TTL = 15 * 60 * 1000

type OIDCReturnTarget = { href: string } | { route: string }

interface StoredOIDCReturn {
    pathname: string
    hash: string
    expiresAt: number
}

/**
 * 发起 OIDC 登录前保存当前页面路径与 hash 路由（仅当前标签页有效），
 * 以便回调落回中控根路径后恢复原节点视角与原页面。
 */
export const saveOIDCReturnTarget = (
    pathname = window.location.pathname,
    hash = window.location.hash,
    now = Date.now()
): void => {
    if (!pathname) {
        return
    }
    const payload: StoredOIDCReturn = {
        pathname,
        hash,
        expiresAt: now + OIDC_RETURN_TTL
    }
    withSessionStorage(storage => {
        storage.setItem(OIDC_RETURN_KEY, JSON.stringify(payload))
    })
}

/**
 * 取出并清除 OIDC 登录前保存的回跳目标。
 * 仅允许跳回同一部署根路径下的主节点或合法节点路径（/n/<id>/）。
 */
export const consumeOIDCReturnTarget = (
    currentPathname = window.location.pathname,
    now = Date.now()
): OIDCReturnTarget | null => {
    const raw = withSessionStorage(storage => {
        const value = storage.getItem(OIDC_RETURN_KEY)
        storage.removeItem(OIDC_RETURN_KEY)
        return value
    })
    if (!raw) {
        return null
    }

    let parsed: unknown
    try {
        parsed = JSON.parse(raw)
    } catch {
        return null
    }
    if (!parsed || typeof parsed !== 'object') {
        return null
    }

    const { pathname, hash, expiresAt } = parsed as Partial<StoredOIDCReturn>
    if (
        typeof pathname !== 'string'
        || typeof hash !== 'string'
        || typeof expiresAt !== 'number'
        || !Number.isFinite(expiresAt)
        || expiresAt <= now
    ) {
        return null
    }

    const current = nodeLocation(currentPathname)
    const target = nodeLocation(pathname)
    const root = current.root
    if (target.root !== root || !root.startsWith('/') || root.startsWith('//') || root.includes('\\')) {
        return null
    }

    if (target.id !== current.id) {
        return { href: nodePath(target.id, root) + (hash.startsWith('#') ? hash : '') }
    }
    return hash.startsWith('#/') && hash !== '#/' ? { route: hash.slice(1) } : null
}
