import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'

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

    it('shows the route container ID in both toolbars without metadata', () => {
        const wrapper = mount(ContainerExec, {
            global: {
                plugins: [createPinia()],
                mocks: { $t: (key: string) => key, $route: { params: { id: 'container-id' } } },
                stubs: { TerminalFileLayout: true }
            }
        })
        try {
            for (const toolbar of ['.toolbar-desktop', '.toolbar-mobile']) {
                expect(wrapper.get(`${toolbar} p`).text()).toBe('container-id')
            }
        } finally {
            wrapper.unmount()
        }
    })
})
