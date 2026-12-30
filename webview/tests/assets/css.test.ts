import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const css = (name: string) => readFileSync(resolve(import.meta.dirname, '../../src/assets', name), 'utf8')

describe('assets', () => {
    it('ships all theme stylesheets', () => {
        for (const name of ['light.css', 'light_base.css', 'light_components.css', 'dark.css']) {
            expect(css(name)).toMatch(/\{[\s\S]*\}/)
        }
    })

    it('shares viewport filling and local scrolling between editor pages', () => {
        const styles = css('light_components.css')
        const page = styles.match(/\.editor-page \{([^}]+)\}/)?.[1]
        expect(page).toContain('flex flex-col')
        expect(page).toContain('height: calc(100dvh - 4rem)')
        expect(styles.match(/\.editor-page > \.page-toolbar \{([^}]+)\}/)?.[1]).toContain('shrink-0')
        expect(styles.match(/\.editor-page > \.card-body \{([^}]+)\}/)?.[1]).toContain('flex min-h-0 flex-1 flex-col overflow-y-auto')
        const editor = styles.match(/\.editor-page \.panel-frame \{([^}]+)\}/)?.[1]
        expect(editor).toContain('flex: 1 1 0')
        expect(editor).toContain('height: 0')
        expect(editor).toContain('min-height: 0')
        expect(styles).toMatch(/\.editor-page \.editor-file > div:first-child \{\s*@apply flex flex-1 flex-col min-h-min;/)
    })

    it('gives every modal a shared full-width card with a desktop cap', () => {
        const card = css('light_components.css').match(/\.modal-card \{([^}]+)\}/)?.[1]
        expect(card).toContain('w-full max-w-3xl')
    })

    it('wraps footer warnings and actions without truncating either', () => {
        const styles = css('light_components.css')
        expect(styles.match(/\.modal-footer \{([^}]+)\}/)?.[1]).toContain('flex flex-wrap items-center justify-end')
        const note = styles.match(/\.modal-footer-note \{([^}]+)\}/)?.[1]
        expect(note).toContain('grow basis-48 min-w-0 flex items-baseline')
        expect(note).not.toContain('line-clamp')
        const text = styles.match(/\.modal-footer-note-text \{([^}]+)\}/)?.[1]
        expect(text).toContain('whitespace-normal wrap-anywhere')
        expect(text).not.toContain('line-clamp')
        expect(`${note} ${text}`).not.toMatch(/\b(?:border|bg-)/)
        expect(styles.match(/\.modal-footer-actions \{([^}]+)\}/)?.[1]).toContain('flex flex-wrap justify-end')
        expect(styles.match(/\.modal-footer-actions > \.btn \{([^}]+)\}/)?.[1]).toContain('min-w-0 h-auto min-h-9 whitespace-normal wrap-anywhere')
    })

    it('leaves spacing around form dividers to the parent layout', () => {
        const divider = css('light_components.css').match(/\.form-divider \{([^}]+)\}/)?.[1]
        expect(divider?.trim()).toBe('@apply border-t border-slate-200;')
    })

    it('shares the standard height for single-line controls and allows toggle rows to grow', () => {
        const styles = css('light_components.css')
        expect(css('light.css')).toContain('--form-control-height: 46px;')
        expect(styles).toMatch(/:where\(input\.input, select\.input, \.form-disclosure, \.form-control\),\s*input\.input \+ \.btn \{\s*height: var\(--form-control-height\);/)
        const toggle = styles.match(/\.toggle-row \{([^}]+)\}/)?.[1]
        expect(toggle).toContain('min-height: var(--form-control-height)')
        expect(toggle).not.toMatch(/(?:^|\s)height:/)
    })

    it('uses standard form dimensions for compose version controls', () => {
        const styles = css('light_components.css')
        const select = styles.match(/\.compose-version-toolbar select\.compose-version-select \{([^}]+)\}/)?.[1]
        expect(select).toContain('min-w-0 flex-1 basis-48')
        expect(select).not.toMatch(/\bh-|\bpy-|\btext-|height:/)
        expect(styles.match(/\.compose-version-toolbar > \.action-group > \.btn \{([^}]+)\}/)?.[1]).toContain('height: var(--form-control-height)')
        expect(styles.match(/\.compose-version-toolbar > \.action-group > \.btn-square \{([^}]+)\}/)?.[1]).toContain('width: var(--form-control-height)')
    })

    it('declares light theme tokens and dark overrides', () => {
        expect(css('light.css')).toContain('--color-primary-500: #0ea5e9')
        expect(css('dark.css')).toContain('--color-primary-500')
        expect(css('light.css')).toContain('--brand-accent:')
        expect(css('light.css')).toContain('--shell-ambient:')
        expect(css('dark.css')).toContain('--brand-accent:')
        expect(css('dark.css')).toContain('--shell-ambient:')
        expect(css('light_components.css')).toContain('.app-shell')
    })

    it('keeps fixed navigation viewport-relative during workspace entry', () => {
        const styles = css('light_components.css')
        const workspace = styles.match(/\.app-workspace \{\s*animation: ([^;]+);/)?.[1]
        expect(workspace).toMatch(/^fadeIn\b/)
        const fade = css('light.css').match(/@keyframes fadeIn \{([\s\S]*?)\n\}/)?.[1]
        expect(fade).toBeDefined()
        expect(fade).not.toMatch(/\b(?:transform|translate|scale)\s*:/)
    })

    it('blends the login form into the full-screen field without a card surface', () => {
        const styles = css('light_components.css')
        expect(styles).toContain('@keyframes loginSlotAssemble')
        expect(styles).toContain('@keyframes loginInputTrace')
        expect(styles).not.toContain('login-card')
        const panel = styles.match(/\.login-shell \{([^}]+)\}/)?.[1]
        expect(panel).toBeDefined()
        expect(panel).not.toMatch(/\b(?:border|box-shadow|backdrop-filter|overflow-hidden)\b/)
    })

    it('leaves room for focus rings and wrapping custom sign-in labels', () => {
        const styles = css('light_components.css')
        const frame = styles.match(/\.login-input-frame \{([^}]+)\}/)?.[1]
        expect(frame).toBeDefined()
        expect(frame).not.toMatch(/overflow-(?:hidden|clip)/)
        const button = styles.match(/\.btn\.login-alt-btn \{([^}]+)\}/)?.[1]
        expect(button).toContain('wrap-anywhere')
        expect(button).toContain('min-height: var(--form-control-height)')
    })
})
