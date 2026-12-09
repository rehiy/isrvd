import { describe, it } from 'vitest'

import ContainerExec from '@/views/docker/container-exec.vue'
import Container from '@/views/docker/container.vue'
import Containers from '@/views/docker/containers.vue'
import Images from '@/views/docker/images.vue'
import Networks from '@/views/docker/networks.vue'
import Registries from '@/views/docker/registries.vue'
import Volumes from '@/views/docker/volumes.vue'
import { expectVueComponents } from '../../support/component'

describe('views/docker', () => {
    it('exports docker resource pages', () => {
        expectVueComponents([ContainerExec, Container, Containers, Images, Networks, Registries, Volumes])
    })
})
