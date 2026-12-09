import { describe, it } from 'vitest'

import ContainerPortSelect from '@/component/docker/container-port-select.vue'
import ContainerSelect from '@/component/docker/container-select.vue'
import ImageSelect from '@/component/docker/image-select.vue'
import { expectVueComponents } from '../../support/component'

describe('component/docker', () => {
    it('exports the three shared selectors', () => {
        expectVueComponents([ContainerPortSelect, ContainerSelect, ImageSelect])
    })
})
