/**
 * 多节点（中控模式）的地址约定。
 *
 * 中控网关把 /n/<节点ID>/ 下的接口转发给所选节点，页面本身仍由中控提供。
 * 前端使用相对路径（baseURL 为 api/、hash 路由），因此切换节点只需要换页面所在的路径前缀。
 */

const NODE_PATH = /^(.*\/)n\/([^/]+)\/$/

// 校验节点 ID 格式
export const validNodeID = (id: string) => id.length >= 10 && !/[^0-9A-Za-z-]/.test(id)

/** 节点列表的查看权限：仅中控模式启用且当前成员可管理节点时才有，用于判断集中管控入口与页面是否可用 */
export const NODE_LIST_PERM = 'GET /api/node/nodes'

/** 当前页面所在的中控根路径（以 / 结尾）与所选节点 ID（本机为空字符串） */
export const nodeLocation = (pathname = window.location.pathname): { root: string; id: string } => {
    // 与相对地址 api/ 一致，先取页面目录：/n 属于 /，/n/<ID>/typo 仍属于该节点。
    const directory = pathname.slice(0, pathname.lastIndexOf('/') + 1)
    const match = directory.match(NODE_PATH)
    if (match) {
        try {
            const id = decodeURIComponent(match[2])
            if (validNodeID(id)) {
                return { root: match[1], id }
            }
        } catch {
            // 非法百分号编码不是节点 ID。
        }
    }
    return { root: directory, id: '' }
}

/** 节点状态的展示：text 为待翻译的文案，cls 为样式类 */
export const nodeStatus = (node: { status: string; online: boolean }): { text: string; cls: string } => {
    if (node.status === 'pending') {
        return { text: '待接入', cls: 'text-slate-500' }
    }
    if (node.status === 'revoked') {
        return { text: '已吊销', cls: 'text-slate-500' }
    }
    if (!node.online) {
        return { text: '离线', cls: 'text-red-500 font-medium' }
    }
    return { text: '在线', cls: 'text-emerald-600 font-medium' }
}

/** 节点可选能力：key 与受管机上报的 features 一致，value 为界面显示名 */
const NODE_FEATURES: Record<string, string> = {
    portmap: '端口转发'
}

/** 协商成功但缺少的可选能力名称（供界面提示「部分功能不可用」）；未协商成功时无从判断，返回空 */
export const nodeMissingFeatures = (node: { negotiated: boolean; features?: string[] }): string[] =>
    node.negotiated ? Object.keys(NODE_FEATURES).filter(key => !node.features?.includes(key)).map(key => NODE_FEATURES[key]) : []

/** 指定节点的同源页面路径，包含部署根目录与末尾斜杠。 */
export const nodePath = (id: string, root = nodeLocation().root): string =>
    root + (id ? `n/${encodeURIComponent(id)}/` : '')

/** 切换到指定节点（空字符串为本机）。整页刷新，使登录态之外的页面状态按新节点重新初始化 */
export const switchNode = (id: string, hash = '') => {
    window.location.href = nodePath(id) + hash
}
