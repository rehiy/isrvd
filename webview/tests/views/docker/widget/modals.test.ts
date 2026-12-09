import { describe, it } from 'vitest'

import ContainerCreateModal from '@/views/docker/widget/container-create-modal.vue'
import ContainerTabs from '@/views/docker/widget/container-tabs.vue'
import ImageBuildModal from '@/views/docker/widget/image-build-modal.vue'
import RegistryPushModal from '@/views/docker/widget/registry-push-modal.vue'
import { expectVueComponents } from '../../../support/component'

describe('views/docker/widget', () => {
    it('exports docker shared widgets', () => {
        expectVueComponents([ContainerCreateModal, ContainerTabs, ImageBuildModal, RegistryPushModal])
    })
})
