import { describe, expect, it } from 'vitest'

import en from '@/locales/messages/en'
import ja from '@/locales/messages/ja'
import zhHant from '@/locales/messages/zh-Hant'

describe('locales/messages', () => {
    it('ships non-empty dictionaries with language metadata', () => {
        for (const mod of [en, ja, zhHant]) {
            expect(mod.label).toBeTruthy()
            expect(mod.code).toBeTruthy()
            expect(Object.keys(mod.messages).length).toBeGreaterThan(100)
        }
    })

    it('uses Chinese source strings as keys', () => {
        for (const mod of [en, ja, zhHant]) {
            const dict = mod.messages
            expect(Object.keys(dict as object).some(key => /[\u4e00-\u9fff]/.test(key))).toBe(true)
        }
    })
})
