import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

import { isLocale, loadLocale, localeMeta, LOCALES, matchLocale, SOURCE, translate, type Locale } from '@/locales'

import { withLocalStorage } from '@/helper/dom'

// ─── 本地存储 ───

// 保存界面语言的键
const LOCALE_KEY = 'app-locale'

/**
 * 读取界面语言：已保存的选择优先，其次按浏览器语言，最后回落源语言（中文）
 *
 * 只有用户主动切换过才会写入存储，所以未切换时始终跟随浏览器语言。
 */
const readLocale = (): Locale => {
    const saved = withLocalStorage(storage => storage.getItem(LOCALE_KEY))
    if (isLocale(saved)) {
        return saved
    }
    return matchLocale(navigator.languages ?? [navigator.language]) ?? SOURCE
}

/** 同步 <html lang> */
const applyLocale = (locale: Locale): void => {
    document.documentElement.lang = localeMeta(locale).tag
}

/**
 * Locale Store - 语言设置
 *
 * 中文是源语言，也是文案的 key；切换语言后所有经 t 输出的文案与请求语言同步生效。
 */
export const useLocaleStore = defineStore('locale', () => {
    // ─── 状态定义 ───

    const locale = ref<Locale>(readLocale())

    /** 当前语言的展示信息 */
    const meta = computed(() => localeMeta(locale.value))

    /** 全部可选语言，供切换入口渲染 */
    const locales = LOCALES

    // ─── 翻译 ───

    /**
     * 翻译文案，未登记译文时返回中文原文
     *
     * 动态片段用 `{0}`、`{1}`... 占位并依次由 args 填充
     */
    function t(key: string, ...args: unknown[]): string {
        return translate(key, locale.value, ...args)
    }

    // ─── 切换 ───

    let generation = 0

    // 切换语言，连续切换时以最后一次为准；加载失败返回 false
    async function setLocale(next: Locale): Promise<boolean> {
        if (!isLocale(next)) {
            return false
        }
        const request = ++generation
        try {
            await loadLocale(next)
        } catch {
            // 旧请求的失败不应打扰已经切换到其他语言的用户。
            return request !== generation
        }
        if (request === generation) {
            withLocalStorage(storage => storage.setItem(LOCALE_KEY, next))
            locale.value = next
            applyLocale(next)
        }
        return true
    }

    /** 在挂载前加载首选语言，失败时仍允许登录，下次启动重试原偏好。 */
    async function initLocale() {
        try {
            await loadLocale(locale.value)
        } catch {
            locale.value = SOURCE
        }
        applyLocale(locale.value)
    }

    return { locale, meta, locales, t, setLocale, initLocale }
})
