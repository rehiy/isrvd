import api from '@/service/api'
import type { NodePortMap } from '@/service/types'

/**
 * 端口转发规则按节点整体替换，增删改都要基于节点最新的规则列表，避免覆盖他人刚做的修改。
 * fn 拿到该节点最新的规则副本，返回修改后的完整列表；返回 null 表示目标规则已不存在，不提交。
 * 返回 false 表示节点或规则已不存在（未提交），调用方负责提示。
 */
export const portmapPatch = async (nodeId: string, fn: (list: NodePortMap[]) => NodePortMap[] | null): Promise<boolean> => {
    const res = await api.nodeList()
    const node = (res.payload || []).find(n => n.id === nodeId)
    const expected = node?.portmaps ?? []
    const next = node ? fn(expected.map(rule => ({ ...rule }))) : null
    if (!next) {
        return false
    }
    await api.nodePortMapUpdate(nodeId, { portmaps: next, expected_portmaps: expected })
    return true
}

/** 编辑和删除只作用于用户确认时看到的完整规则。 */
export const portmapIs = (a: NodePortMap, b: NodePortMap): boolean =>
    a.proto === b.proto && a.bind === b.bind && a.listen === b.listen &&
    a.target === b.target && (a.name ?? '') === (b.name ?? '')

// 转发规则的监听地址，IPv6 加方括号
export const portmapAddress = (rule: NodePortMap): string =>
    rule.bind.includes(':') ? `[${rule.bind}]:${rule.listen}` : `${rule.bind}:${rule.listen}`
