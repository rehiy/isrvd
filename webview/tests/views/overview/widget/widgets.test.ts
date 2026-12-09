import { describe, expect, it, vi } from 'vitest'

import Docker from '@/views/overview/widget/docker.vue'
import ResourceTrendCard from '@/views/overview/widget/resource-trend-card.vue'
import System from '@/views/overview/widget/system.vue'
import Updater from '@/views/overview/widget/updater.vue'
import * as swarmHistory from '@/views/overview/widget/swarm-history'
import { expectVueComponents } from '../../../support/component'
import { trendCardProps } from '../../../support/fixtures'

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

    it('exposes swarm history helpers', () => {
        expect(swarmHistory.uniqueSwarmSources([]).size).toBe(0)
        expect(swarmHistory.mergeSwarmHistory).toBeTypeOf('function')
    })
})
