import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import type { DockerContainerInfo } from '@/service/types'
import { COMPOSE_PROJECT_LABEL, COMPOSE_SERVICE_LABEL } from '@/service/types/docker'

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

    it.each([true, false])('places Compose metadata beside the image with detail permission=%s', async canRead => {
        const pinia = createPinia()
        const portal = usePortal(pinia)
        vi.spyOn(portal, 'hasPerm').mockImplementation(permission => canRead && permission === 'GET /api/docker/container/:id')
        const compose: DockerContainerInfo = {
            id: 'compose-id', name: 'sample', image: 'registry.example.com/nginx:1', state: 'running',
            status: 'Up 1 hour', ports: ['80/tcp'], created: 1700000000,
            labels: { [COMPOSE_PROJECT_LABEL]: 'sample-project', [COMPOSE_SERVICE_LABEL]: 'web' }
        }
        const standalone: DockerContainerInfo = { ...compose, id: 'standalone-id', name: 'standalone', labels: {} }
        const wrapper = mount(Containers, {
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string) => key },
                stubs: { RouterLink: { template: '<a><slot /></a>' }, PageSearch: true, ContainerCreateModal: true, ContainerEditModal: true }
            }
        })
        try {
            await flushPromises()
            wrapper.vm.containers = [compose, standalone]
            await wrapper.vm.$nextTick()
            const table = wrapper.get('.card-table-desktop > .data-table')
            expect(table.find('thead > .data-table-heading').exists()).toBe(true)
            const rows = table.findAll('.data-table-body > .data-table-row')
            expect(rows[0].find('td.td-resource').exists()).toBe(true)
            const cards = wrapper.findAll('.card-list-mobile > .card-interactive')
            expect(rows).toHaveLength(2)
            expect(cards).toHaveLength(2)
            for (const item of [rows[0], cards[0]]) {
                const badge = item.get('.badge-xs.badge-muted')
                expect(badge.text()).toBe('Compose')
                expect(badge.attributes('title')).toBe('Compose: sample-project / web')
                expect(badge.classes()).toContain('shrink-0')
                const image = badge.element.parentElement?.querySelector('code')
                expect(image?.textContent).toBe('nginx:1')
                expect(image?.getAttribute('title')).toBe(compose.image)
                expect(image?.classList.contains('truncate')).toBe(true)
                expect(item.find('a').exists()).toBe(canRead)
                expect(item.find('.badge-warning').exists()).toBe(false)
            }
            expect(rows[0].findAll('td')[1].text()).toBe('running')
            expect(cards[0].get('.mb-3').text()).toBe('running')
            for (const item of [rows[1], cards[1]]) {
                expect(item.find('.badge-xs').exists()).toBe(false)
            }
            compose.labels = { [COMPOSE_PROJECT_LABEL]: 'sample-project' }
            wrapper.vm.containers = [compose]
            await wrapper.vm.$nextTick()
            expect(wrapper.findAll('.badge-muted').map(badge => badge.attributes('title'))).toEqual(['Compose: sample-project', 'Compose: sample-project'])
            wrapper.vm.searchText = 'sample-project'
            expect(wrapper.vm.filteredContainers).toHaveLength(1)
            wrapper.vm.searchText = 'missing-project'
            expect(wrapper.vm.filteredContainers).toHaveLength(0)
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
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
