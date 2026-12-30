import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { loadLocale, translate } from '@/locales'
import api from '@/service/api'
import { usePortal } from '@/stores'
import Docker from '@/views/overview/widget/docker.vue'
import ResourceTrendCard from '@/views/overview/widget/resource-trend-card.vue'
import System from '@/views/overview/widget/system.vue'
import Updater from '@/views/overview/widget/updater.vue'
import * as swarmHistory from '@/views/overview/widget/swarm-history'
import { expectVueComponents } from '../../../support/component'
import { trendCardProps } from '../../../support/fixtures'

vi.mock('@/service/api', () => ({ default: { overviewVersion: vi.fn(), overviewUpgrade: vi.fn() } }))

vi.mock('@/helper/chart', async importOriginal => ({
    ...await importOriginal<typeof import('@/helper/chart')>(),
    default: class {
        constructor(_canvas: HTMLCanvasElement, public config: { data: unknown; options: unknown }) {}
        get data() {
            return this.config.data
        }
        get options() {
            return this.config.options
        }
        update() {}
        destroy() {}
    }
}))

describe('views/overview/widget', () => {
    it('mounts overview blocks without requiring a canvas renderer', () => {
        expectVueComponents([Docker, [ResourceTrendCard, trendCardProps], System, Updater])
    })

    it.each([
        ['zh-Hans', '临时容器拉取最新镜像并重启，升级期间服务会短暂中断'],
        ['zh-Hant', '臨時容器拉取最新鏡像並重啟，升級期間服務會短暫中斷'],
        ['en', 'A temporary container pulls the latest image and restarts, the service is briefly interrupted'],
        ['ja', '一時コンテナは最新のイメージを取得して再起動し、アップグレード中にサービスは一時的に中断されます'],
    ])('renders the Docker upgrade footer without trailing punctuation in %s', async (locale, note) => {
        const pinia = createPinia()
        await loadLocale(locale)
        const permissions = vi.spyOn(usePortal(pinia), 'hasPerm').mockImplementation(route =>
            route === 'GET /api/overview/version' || route === 'POST /api/docker/container'
        )
        const updaterImage = 'rehiy/docker-updater:latest'
        vi.mocked(api.overviewVersion).mockResolvedValueOnce({
            success: true,
            payload: { current: '1.0.0', latest: '2.0.0', hasUpdate: true, release: '', updaterImage },
        })
        const wrapper = mount(Updater, {
            props: { selfContainer: { id: 'test-id', name: 'isrvd', image: 'isrvd', state: 'running', status: '', ports: [], created: 0 } },
            global: { plugins: [pinia], mocks: { $t: (key: string) => translate(key, locale) }, stubs: { Teleport: true } },
        })
        try {
            await flushPromises()
            await wrapper.get('.btn-emerald').trigger('click')
            const footer = wrapper.get('.modal-footer-note-text')
            expect(footer.get('code').text()).toBe(updaterImage)
            expect(footer.text()).toBe(`${translate('将通过', locale)} ${updaterImage} ${note}`)
        } finally {
            wrapper.unmount()
            permissions.mockRestore()
        }
    })

    it('runs the binary upgrade from the shared button and shows its busy state', async () => {
        const pinia = createPinia()
        const permissions = vi.spyOn(usePortal(pinia), 'hasPerm').mockImplementation(route =>
            route === 'GET /api/overview/version' || route === 'POST /api/overview/upgrade'
        )
        vi.mocked(api.overviewVersion).mockResolvedValueOnce({
            success: true,
            payload: { current: '1.0.0', latest: '2.0.0', hasUpdate: true, release: '', updaterImage: '' },
        })
        let finishUpgrade = () => {}
        const upgrade = vi.mocked(api.overviewUpgrade).mockImplementationOnce(() => new Promise(resolve => {
            finishUpgrade = () => resolve({ success: false })
        }))
        const wrapper = mount(Updater, {
            global: { plugins: [pinia], mocks: { $t: (key: string) => key }, stubs: { Teleport: true } },
        })
        try {
            await flushPromises()
            const button = wrapper.get<HTMLButtonElement>('button[title="下载最新版本并重启"]')
            expect(button.find('.fa-circle-up').exists()).toBe(true)
            await button.trigger('click')
            expect(upgrade).toHaveBeenCalledOnce()
            expect(button.element.disabled).toBe(true)
            expect(button.attributes('aria-busy')).toBe('true')
            expect(button.find('.fa-spinner').exists()).toBe(true)
            finishUpgrade()
            await flushPromises()
            expect(button.element.disabled).toBe(false)
        } finally {
            finishUpgrade()
            wrapper.unmount()
            permissions.mockRestore()
        }
    })

    it('exposes swarm history helpers', () => {
        expect(swarmHistory.uniqueSwarmSources([]).size).toBe(0)
        expect(swarmHistory.mergeSwarmHistory).toBeTypeOf('function')
    })
})
