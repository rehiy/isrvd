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

    it('limits long-label action styling to compact compose footers', () => {
        const styles = css('light_components.css')
        const actions = styles.match(/\.modal-footer-inline > \.btn \{([^}]+)\}/)?.[1]
        expect(actions).toContain('w-auto min-w-0 h-auto min-h-9 whitespace-normal')
        expect(actions).not.toMatch(/\bpy-/)
        expect(actions).toContain('overflow-wrap: anywhere')
        expect(styles).toMatch(/\.modal-footer-inline > \.btn > i \{\s*flex-shrink: 0;/)
        expect(styles).not.toMatch(/\.modal-footer > \.btn \{/)
    })

    it('keeps compact modal notes beside desktop actions and out of mobile footers', () => {
        const styles = css('light_components.css')
        expect(styles.match(/\.modal-footer-inline \{([\s\S]*?)\n {2}\}/)?.[1]).toContain('grid-template-columns: minmax(0, 1fr) auto auto')
        expect(styles.match(/\.modal-footer-inline > \.modal-footer-note \{([^}]+)\}/)?.[1]).toContain('hidden sm:block w-auto truncate')
        expect(styles.match(/\.modal-footer-inline > \.btn \{([^}]+)\}/)?.[1]).toContain('w-auto min-w-0')
    })

    it('uses standard form dimensions for compose version controls', () => {
        const styles = css('light_components.css')
        const select = styles.match(/\.compose-version-toolbar select\.compose-version-select \{([^}]+)\}/)?.[1]
        expect(select).toContain('min-w-0 flex-1 basis-48')
        expect(select).not.toMatch(/\bh-|\bpy-|\btext-|height:/)
        expect(styles.match(/select\.input \{([^}]+)\}/)?.[1]).toContain('height: 46px')
        expect(styles.match(/\.compose-version-toolbar > \.action-group > \.btn \{([^}]+)\}/)?.[1]).toContain('height: 46px')
        expect(styles.match(/\.compose-version-toolbar > \.action-group > \.btn-square \{([^}]+)\}/)?.[1]).toContain('width: 46px')
    })

    it('declares light theme tokens and dark overrides', () => {
        expect(css('light.css')).toContain('--color-primary-500: #0ea5e9')
        expect(css('dark.css')).toContain('--color-primary-500')
    })
})
