import { beforeEach, describe, expect, it } from 'vitest'

import { BLOB_THRESHOLD, blobPut, blobRead, clearCopilotBlobs, packToolResult } from '@/helper/copilot/blob'
import { getPageInstruction, systemInstruction } from '@/helper/copilot/instructions'
import { copilotSessionSignal } from '@/helper/copilot/api'

beforeEach(() => clearCopilotBlobs())

describe('helper/copilot blob', () => {
    it('stores and reads text in chunks', () => {
        const id = blobPut('abcdef')
        expect(blobRead(id, { offset: 2, limit: 3 })).toEqual({ success: true, total: 6, offset: 2, limit: 3, content: 'cde' })
        expect(blobRead(id, { path: 'a' })).toEqual({ success: false, message: '暂存内容不是合法 JSON，请改用 offset/limit 分段读取' })
        expect(blobRead('missing', {})).toMatchObject({ success: false })
    })

    it('resolves paths including negative array indices', () => {
        const id = blobPut(JSON.stringify({ list: [{ name: 'a' }, { name: 'b' }] }))
        expect(blobRead(id, { path: 'list[-1].name' })).toEqual({ success: true, content: '"b"' })
        expect(blobRead(id, { path: 'missing' })).toMatchObject({ success: false })
    })

    it('evicts the oldest blob beyond capacity', () => {
        const ids = Array.from({ length: 21 }, (_, i) => blobPut(`v${i}`))
        expect(blobRead(ids[0], {})).toMatchObject({ success: false })
        expect(blobRead(ids[20], {})).toMatchObject({ success: true })
    })

    it('packs small results inline and large sanitized results into blobs', () => {
        expect(packToolResult({ success: true, message: 'ok', payload: 1 })).toMatchObject({ success: true })
        const big = packToolResult({ success: true, message: 'ok', payload: 'x'.repeat(BLOB_THRESHOLD) }) as Record<string, unknown>
        expect(big.truncated).toBe(true)
        expect(blobRead(String(big.blobId), { limit: 10 })).toMatchObject({ success: true })
    })
})

describe('helper/copilot instructions', () => {
    it('provides a system instruction and page-specific hints', () => {
        expect(systemInstruction.length).toBeGreaterThan(100)
        expect(getPageInstruction('/account/members')).toContain('成员管理')
        expect(getPageInstruction('/unknown-page')).toBe('')
        expect(getPageInstruction('https://center.example.invalid/#/system/config')).toContain('系统配置')
    })

    it('exposes the session abort signal', () => {
        expect(copilotSessionSignal()).toBeInstanceOf(AbortSignal)
    })
})
