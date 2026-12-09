import { describe, expect, it } from 'vitest'

import Deploy from '@/views/compose/deploy.vue'
import Marketplace from '@/views/compose/marketplace.vue'
import * as pick from '@/views/compose/marketplace-pick'
import { expectVueComponents } from '../../support/component'

describe('views/compose', () => {
    it('exports deploy and marketplace pages', () => {
        expectVueComponents([Deploy, Marketplace])
    })

    it('holds a pick only for the matching target and session', () => {
        const selection = { name: 'redis', compose: 'services: {}' }
        pick.holdMarketplacePick(selection, 'docker', 7)
        expect(pick.takeMarketplacePick('swarm', 7)).toBeUndefined()
        expect(pick.takeMarketplacePick('docker', 8)).toBeUndefined()
        expect(pick.takeMarketplacePick('docker', 7)).toBe(selection)
        expect(pick.takeMarketplacePick('docker', 7)).toBeUndefined()

        const cancel = pick.holdMarketplacePick(selection, 'docker', 9)
        cancel()
        expect(pick.takeMarketplacePick('docker', 9)).toBeUndefined()
    })
})
