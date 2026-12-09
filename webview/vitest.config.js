import { resolve } from 'path'
import { defineConfig } from 'vitest/config'
import viteConfig from './vite.config.js'

// 只复用构建配置的插件与别名，避免把 dev server proxy 带进测试进程。
export default defineConfig({
  plugins: viteConfig.plugins,
  resolve: {
    alias: { '@': resolve(import.meta.dirname, 'src') }
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['tests/support/setup.ts'],
    include: ['tests/**/*.test.ts'],
    restoreMocks: true,
    unstubGlobals: true,
    coverage: {
      provider: 'v8',
      include: ['src/**/*.{ts,vue}'],
      reporter: ['text-summary']
    }
  }
})
