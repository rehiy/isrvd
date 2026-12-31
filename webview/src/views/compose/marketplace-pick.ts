import type { ComposeDeployTarget, ComposeMarketplacePick } from '@/service/types'

// 从应用市场选中、等待部署页取用的应用
let pending: { pick: ComposeMarketplacePick; target: ComposeDeployTarget; session: number } | undefined

// 暂存选中的模板供部署页读取，返回撤销函数。
export function holdMarketplacePick(pick: ComposeMarketplacePick, target: ComposeDeployTarget, session: number) {
    const selection = { pick, target, session }
    pending = selection
    return () => {
        if (pending === selection) {
            pending = undefined
        }
    }
}

// 取出并清除暂存的模板，目标或会话不匹配时返回 undefined。
export function takeMarketplacePick(target: ComposeDeployTarget, session: number): ComposeMarketplacePick | undefined {
    if (pending?.target !== target || pending.session !== session) {
        return undefined
    }
    const { pick } = pending
    pending = undefined
    return pick
}
