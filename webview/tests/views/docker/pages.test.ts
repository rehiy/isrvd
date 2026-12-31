import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import { usePortal } from '@/stores'

import api from '@/service/api'
import type { DockerContainerInfo } from '@/service/types'
import { COMPOSE_PROJECT_LABEL, COMPOSE_SERVICE_LABEL } from '@/service/types/docker'

import ContainerExec from '@/views/docker/container-exec.vue'
import ContainerLogs from '@/views/docker/container-logs.vue'
import Container from '@/views/docker/container.vue'
import Containers from '@/views/docker/containers.vue'
import Images from '@/views/docker/images.vue'
import Networks from '@/views/docker/networks.vue'
import Registries from '@/views/docker/registries.vue'
import Volumes from '@/views/docker/volumes.vue'
import ServiceLogs from '@/views/swarm/service-logs.vue'
import { expectVueComponents } from '../../support/component'

vi.mock('@/service/api', () => {
    const emptyResponse = () => Promise.resolve({})
    return { default: {
        dockerNetworkList: vi.fn(emptyResponse),
        dockerTerminalContainer: emptyResponse,
        dockerContainerInspect: emptyResponse,
        dockerContainerList: emptyResponse,
        dockerImageList: emptyResponse,
        dockerInfo: emptyResponse,
        dockerRegistryList: emptyResponse,
        dockerVolumeList: emptyResponse,
    } }
})

describe('views/docker', () => {
    it('exports docker resource pages', () => {
        expectVueComponents([ContainerExec, Container, Containers, Images, Networks, Registries, Volumes])
    })

    it('keeps built-in Docker networks protected in both layouts', async () => {
        const pinia = createPinia()
        vi.spyOn(usePortal(pinia), 'hasPerm').mockImplementation(permission => permission === 'POST /api/docker/network/:id/action')
        const expected = [
            ['bridge', '默认桥接网络不可删除'], ['host', '主机网络不可删除'], ['none', '空网络不可删除'], ['custom', '删除'],
        ]
        vi.mocked(api.dockerNetworkList).mockResolvedValueOnce({
            success: true,
            payload: expected.map(([name]) => ({ id: name, name, driver: 'bridge', subnet: '', scope: 'local' })),
        })
        const wrapper = mount(Networks, {
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string, name?: string) => name ? key.replace('{0}', name) : key },
                stubs: { RouterLink: true, PageSearch: true, NetworkCreateModal: true },
            },
        })
        try {
            await flushPromises()
            for (const layout of ['.table-actions', '.card-actions']) {
                const buttons = wrapper.findAll<HTMLButtonElement>(`${layout} button`)
                expect(buttons.map(button => button.attributes('title'))).toEqual(expected.map(([, title]) => title))
                expect(buttons.map(button => button.element.disabled)).toEqual([true, true, true, false])
            }
        } finally {
            wrapper.unmount()
        }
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
            expect(table.find('thead > .data-table-head').exists()).toBe(true)
            const rows = table.findAll('.data-table-body > .data-table-row')
            expect(rows[0].find('td.td-resource').exists()).toBe(true)
            const cards = wrapper.findAll('.card-list-mobile > .card-interactive')
            expect(rows).toHaveLength(2)
            expect(cards).toHaveLength(2)
            for (const item of [rows[0], cards[0]]) {
                const badge = item.get('span.badge-xs.badge-muted')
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
                expect(item.find('span.badge-xs.badge-muted').exists()).toBe(false)
            }
            compose.labels = { [COMPOSE_PROJECT_LABEL]: 'sample-project' }
            wrapper.vm.containers = [compose]
            await wrapper.vm.$nextTick()
            expect(wrapper.findAll('span.badge-muted').map(badge => badge.attributes('title'))).toEqual(['Compose: sample-project', 'Compose: sample-project'])
            wrapper.vm.searchText = 'sample-project'
            expect(wrapper.vm.filteredContainers).toHaveLength(1)
            wrapper.vm.searchText = 'missing-project'
            expect(wrapper.vm.filteredContainers).toHaveLength(0)
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })

    it.each([
        ['/api/docker/container/resource-id/logs', ContainerLogs],
        ['/api/swarm/service/resource-id/logs', ServiceLogs],
    ] as const)('opens %s directly and changes the tail without starting a stopped stream', async (path, page) => {
        const sources: LogSource[] = []
        class LogSource extends EventTarget {
            onmessage?: (event: MessageEvent) => void
            close = vi.fn()

            constructor(readonly url: string) {
                super()
                sources.push(this)
            }
        }
        vi.stubGlobal('EventSource', LogSource)
        const pinia = createPinia()
        const portal = usePortal(pinia)
        portal.token = 'test-token'
        const notify = vi.spyOn(portal, 'showNotification')
        const wrapper = mount(page, {
            global: {
                plugins: [pinia],
                mocks: { $t: (key: string) => key, $route: { params: { id: 'resource-id' } } },
                stubs: { ResourceTabs: true }
            }
        })
        try {
            await wrapper.vm.$nextTick()
            expect(sources).toHaveLength(1)
            const url = new URL(sources[0].url)
            expect(url.pathname).toBe(path)
            expect(url.searchParams.get('token')).toBe('test-token')
            expect(url.searchParams.get('tail')).toBe('100')
            expect(url.searchParams.get('lang')).toBe(portal.locale)
            expect(wrapper.findAll('.toolbar-desktop button').map(button => button.text())).toEqual(['停止'])
            sources[0].dispatchEvent(new Event('open'))
            for (const chunk of [' first line\r', '\nunfinished', ' line\n\n', 'last line ']) {
                sources[0].onmessage?.(new MessageEvent('message', { data: JSON.stringify(chunk) }))
            }
            sources[0].dispatchEvent(new Event('end'))
            sources[0].dispatchEvent(new Event('error'))
            await wrapper.vm.$nextTick()
            expect(wrapper.get('pre').element.textContent).toBe(' first line\r\nunfinished line\n\nlast line ')
            expect(sources[0].close).toHaveBeenCalledOnce()
            expect(notify).not.toHaveBeenCalled()

            const [desktopTail, mobileTail] = wrapper.findAll<HTMLSelectElement>('select')
            await mobileTail.setValue('200')
            expect(desktopTail.element.value).toBe('200')
            expect(sources).toHaveLength(1)
            expect(wrapper.get('pre').element.textContent).toBe(' first line\r\nunfinished line\n\nlast line ')
            await wrapper.get('.toolbar-desktop button[aria-label="连接"]').trigger('click')
            expect(sources).toHaveLength(2)
            expect(new URL(sources[1].url).searchParams.get('tail')).toBe('200')
            await desktopTail.setValue('500')
            expect(mobileTail.element.value).toBe('500')
            expect(sources[1].close).toHaveBeenCalledOnce()
            expect(sources).toHaveLength(3)
            expect(new URL(sources[2].url).searchParams.get('tail')).toBe('500')

            const latest = 'a'.repeat(299_999) + '\n'
            const status = wrapper.get('[role="status"]')
            expect(status.text()).toBe('')
            sources[2].onmessage?.(new MessageEvent('message', { data: JSON.stringify(`old${latest}`) }))
            await wrapper.vm.$nextTick()
            expect(wrapper.get('pre').element.textContent).toBe(latest)
            expect(status.text()).toBe('日志过长，仅显示最新内容')
            expect(wrapper.get('pre').element.contains(status.element)).toBe(false)

            await wrapper.get('.toolbar-desktop button[aria-label="停止"]').trigger('click')
            expect(sources[2].close).toHaveBeenCalledOnce()
            await desktopTail.setValue('50')
            expect(sources).toHaveLength(3)
            expect(wrapper.get('pre').element.textContent).toBe(latest)
            expect(status.text()).toBe('日志过长，仅显示最新内容')
            portal.token = 'renewed-token'
            await wrapper.get('.md\\:hidden button[aria-label="连接"]').trigger('click')
            expect(wrapper.get('pre').text()).toBe('等待日志输出...')
            expect(status.text()).toBe('')
            const reopened = new URL(sources[3].url)
            expect(reopened.searchParams.get('tail')).toBe('50')
            expect(reopened.searchParams.get('token')).toBe('renewed-token')
            sources[3].dispatchEvent(new MessageEvent('error', { data: 'stream unavailable' }))
            expect(sources[3].close).toHaveBeenCalledOnce()
            expect(notify).toHaveBeenCalledExactlyOnceWith('error', 'stream unavailable')
            await wrapper.vm.$nextTick()
            await wrapper.get('.toolbar-desktop button[aria-label="连接"]').trigger('click')
        } finally {
            wrapper.unmount()
            vi.unstubAllGlobals()
        }
        expect(sources).toHaveLength(5)
        expect(sources[4].close).toHaveBeenCalledOnce()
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
