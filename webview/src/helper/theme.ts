import { withLocalStorage } from './dom'

export type ThemeMode = 'light' | 'dark' | 'system'

// 保存主题设置的键
const THEME_KEY = 'app-theme'
// 无法写入浏览器存储时，仅在本次访问中使用的主题
let temporaryMode: ThemeMode | undefined
/** 选项展示顺序 */
export const THEME_MODES: ThemeMode[] = ['light', 'dark', 'system']

// 各主题的图标与名称
export const THEME_META: Record<ThemeMode, { icon: string; label: string }> = {
    light: { icon: 'fas fa-sun', label: '浅色模式' },
    dark: { icon: 'fas fa-moon', label: '深色模式' },
    system: { icon: 'fas fa-desktop', label: '跟随系统' }
}

// 系统是否使用深色模式
const prefersDark = (): boolean => window.matchMedia('(prefers-color-scheme: dark)').matches

// 将主题应用到页面，跟随系统时读取系统偏好。
const applyTheme = (mode: ThemeMode): void => {
    const isDark = mode === 'dark' || (mode === 'system' && prefersDark())
    document.documentElement.classList.toggle('dark', isDark)
}

/** 读取已保存的主题模式，未保存则视为 system */
export const getThemeMode = (): ThemeMode => {
    const stored = temporaryMode ?? withLocalStorage(storage => storage.getItem(THEME_KEY))
    return stored === 'light' || stored === 'dark' ? stored : 'system'
}

/** 根据 localStorage 或系统偏好初始化主题，并在 system 模式下跟随系统切换 */
export const initTheme = (): void => {
    applyTheme(getThemeMode())
    window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
        if (getThemeMode() === 'system') {
            applyTheme('system')
        }
    })
}

/** 设置主题：light/dark 持久化，system 清除存储以恢复跟随系统 */
export const setThemeMode = (mode: ThemeMode): void => {
    const saved = withLocalStorage(storage => {
        if (mode === 'system') {
            storage.removeItem(THEME_KEY)
        } else {
            storage.setItem(THEME_KEY, mode)
        }
        return true
    })
    temporaryMode = saved ? undefined : mode
    applyTheme(mode)
}
