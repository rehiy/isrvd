import { describe, expect, it } from 'vitest'

import { LOCALES, SOURCE, loadLocale, isLocale, localeMeta, matchLocale, translate } from '@/locales'

describe('locales', () => {
    it('declares source and available languages', () => {
        expect(SOURCE).toBe('zh-Hans')
        expect(LOCALES.map(item => item.code)).toContain('zh-Hant')
        expect(isLocale('en')).toBe(true)
        expect(isLocale('unknown')).toBe(false)
    })

    it('falls back to source metadata and matches browser tags', () => {
        expect(localeMeta('unknown').code).toBe(SOURCE)
        expect(matchLocale(['zh-TW', 'en-US'])).toBe('zh-Hant')
        expect(matchLocale(['en-US'])).toBe('en')
        expect(matchLocale([])).toBeUndefined()
    })

    it('loads dictionaries independently from their menu metadata', async () => {
        expect(translate('刷新', 'en')).toBe('刷新')
        await loadLocale('en')
        expect(translate('刷新', 'en')).toBe('Refresh')
        expect(translate('刷新', 'ja')).toBe('刷新')
        await loadLocale('ja')
        expect(translate('刷新', 'ja')).not.toBe('刷新')
    })

    it('keeps untranslated strings in Chinese and substitutes placeholders', () => {
        const key = '未登记的占位词条'
        expect(translate(key, 'en')).toBe(key)
        expect(translate(key, SOURCE, 1)).toBe(key)
    })
})
