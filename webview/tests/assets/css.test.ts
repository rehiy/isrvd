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

    it('declares light theme tokens and dark overrides', () => {
        expect(css('light.css')).toContain('--color-primary-500: #0ea5e9')
        expect(css('dark.css')).toContain('--color-primary-500')
    })
})
