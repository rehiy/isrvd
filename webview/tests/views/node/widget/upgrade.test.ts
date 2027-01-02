import { flushPromises, mount } from '@vue/test-utils'
import { AxiosError } from 'axios'
import { createPinia } from 'pinia'
import { afterEach, beforeEach, expect, it, onTestFinished, vi } from 'vitest'

import { usePortal } from '@/stores'
import api from '@/service/api'
import type { BootstrapData, NodeInfo } from '@/service/types'
import NodeUpgradeModal from '@/views/node/widget/node-upgrade-modal.vue'

vi.unmock('@/service/api')

const node = (name: string, status: NodeInfo['status'] = 'active', online = true): NodeInfo => ({
    name, id: 'test-node-' + name, status, online, hostname: name, os: 'linux', arch: 'arm64',
    latency: 1, negotiated: true, createdAt: '', agentVersion: '1.0.0',
})
const agents = [node('one'), node('two'), node('three'), node('four')]
const targets = [...agents.map(agent => agent.id), '']
const offline = node('offline', 'active', false)
const version = { current: '1.0.0', latest: '1.1.0', release: '', hasUpdate: true, updaterImage: '' }

beforeEach(() => {
    vi.useFakeTimers()
    vi.spyOn(api, 'nodeList').mockResolvedValue({
        success: true, payload: [...agents, offline, node('pending', 'pending'), node('revoked', 'revoked')],
    })
    vi.spyOn(api, 'overviewVersion').mockResolvedValue({ success: true, payload: version })
    vi.spyOn(api, 'nodeUpgradeProbe').mockResolvedValue({ success: true, payload: { probe: { docker: false } } as BootstrapData })
    vi.spyOn(api, 'overviewUpgrade').mockResolvedValue({ success: true })
    vi.spyOn(api, 'overviewCurrentVersion').mockResolvedValue({ success: true, payload: { ...version, current: version.latest } })
})

afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
})

async function open(id?: string) {
    const pinia = createPinia()
    const portal = usePortal(pinia)
    portal.permissionsLoaded = true
    portal.founder = true
    const wrapper = mount(NodeUpgradeModal, {
        attachTo: document.body,
        global: {
            plugins: [pinia], stubs: { Teleport: true },
            mocks: { $t: (key: string, ...args: number[]) => key.replace(/\{(\d+)\}/g, (_, n) => String(args[n])) },
        },
    })
    onTestFinished(() => wrapper.unmount())
    await wrapper.vm.show(id)
    await flushPromises()
    const submit = () => wrapper.get<HTMLButtonElement>('.modal-actions .btn-primary')
    const select = async () => {
        for (const name of [...agents.map(agent => agent.name), '中控']) {
            await wrapper.get(`li input[aria-label="${name}"]`).setValue(true)
        }
    }
    return { wrapper, submit, portal, select }
}

it('enables update after selection without a count or an extra confirmation checkbox', async () => {
    const { wrapper, submit, select } = await open()
    expect(submit().element.disabled).toBe(true)
    await select()
    expect(submit().element.disabled).toBe(false)
    expect(wrapper.find('header .item-subtitle').exists()).toBe(false)
    expect(api.overviewUpgrade).not.toHaveBeenCalled()
    expect(wrapper.get('.modal-note').text()).toBe('更新重启服务期间请保持本页打开')
    expect(wrapper.get('button[aria-label="重新检查"]').classes()).toContain('btn-icon-sm')
    expect(wrapper.findAll('input[type="checkbox"]')).toHaveLength(6)
    expect(wrapper.findAll('li .select-corner')).toHaveLength(5)
})

it('toggles the corner checkmark by clicking the entire node row', async () => {
    const { wrapper, submit } = await open()
    const row = () => wrapper.get<HTMLLabelElement>('li:first-child label.select-item-primary')
    const checkbox = () => row().get<HTMLInputElement>('input.sr-only')

    expect(wrapper.find('.select-corner').exists()).toBe(false)
    expect(row().attributes('data-selected')).toBe('false')
    row().element.click()
    await wrapper.vm.$nextTick()
    expect(checkbox().element.checked).toBe(true)
    expect(row().attributes('data-selected')).toBe('true')
    expect(submit().element.disabled).toBe(false)
    expect(wrapper.get('.select-corner').attributes('aria-hidden')).toBe('true')

    row().element.click()
    await wrapper.vm.$nextTick()
    expect(checkbox().element.checked).toBe(false)
    expect(wrapper.find('.select-corner').exists()).toBe(false)
    expect(submit().element.disabled).toBe(true)
})

it('checks active online nodes only and waits for each target before updating the controller', async () => {
    const { wrapper, submit, select } = await open()
    expect(wrapper.findAll('li')).toHaveLength(6)
    expect(wrapper.get('li:first-child').text()).toContain('中控')
    expect(wrapper.get<HTMLInputElement>('li input[aria-label="offline"]').element.disabled).toBe(true)
    expect(wrapper.findAll('li input:checked')).toHaveLength(0)
    expect(api.overviewVersion).toHaveBeenCalledTimes(5)
    expect(api.overviewUpgrade).not.toHaveBeenCalled()
    await select()
    expect(submit().element.disabled).toBe(false)
    await submit().trigger('click')
    await submit().trigger('click')
    await flushPromises()
    expect(api.overviewUpgrade).toHaveBeenCalledOnce()
    expect(wrapper.find('button[aria-label="重新检查"]').exists()).toBe(false)
    expect(wrapper.get<HTMLButtonElement>('button[aria-label="关闭"]').element.disabled).toBe(true)
    expect(wrapper.get('header .item-subtitle').text()).toBe('已更新 0 / 5 台')
    expect(wrapper.get('.modal-note').text()).not.toContain('已更新')
    for (const [index, id] of targets.entries()) {
        expect(vi.mocked(api.overviewUpgrade).mock.calls[index][1]).toBe(id)
        expect(api.overviewCurrentVersion).toHaveBeenCalledTimes(index)
        await vi.advanceTimersByTimeAsync(3000)
        expect(vi.mocked(api.overviewCurrentVersion).mock.calls[index][2]).toBe(id)
    }
    expect(api.overviewUpgrade).toHaveBeenCalledTimes(5)
    expect(wrapper.get('header .item-subtitle').text()).toBe('已更新 5 / 5 台')
    expect(submit().text()).toBe('刷新页面')
    expect(submit().element.disabled).toBe(false)
    expect(wrapper.get('.modal-actions .btn-secondary').text()).toBe('关闭')
    expect(wrapper.findAll('button').filter(button => button.text() === '刷新页面')).toHaveLength(1)
    expect(wrapper.find('.modal-note').exists()).toBe(false)
})

it('leaves later agents and the controller untouched after a failure', async () => {
    const { wrapper, submit, select } = await open()
    await select()
    const rejected = Object.assign(new AxiosError('unavailable'), {
        response: { status: 503, data: { success: false, message: '服务正在重载' } },
    })
    vi.mocked(api.overviewUpgrade).mockResolvedValueOnce({ success: true }).mockRejectedValueOnce(rejected)
    await submit().trigger('click')
    await vi.advanceTimersByTimeAsync(30000)
    expect(vi.mocked(api.overviewUpgrade).mock.calls.map(call => call[1])).toEqual(targets.slice(0, 2))
    expect(wrapper.get('header .item-subtitle').text()).toBe('已更新 1 / 5 台')
    expect(wrapper.text()).toContain('更新已停止，请核实当前版本后重新检查。')
    expect(wrapper.find('.modal-note').exists()).toBe(false)
    expect(wrapper.text()).toContain('更新失败')
    expect(wrapper.text()).toContain('HTTP 503 · 服务正在重载')
    expect(wrapper.get('li:first-child').text()).toContain('未执行')
})

it.each(['stop', 'logout'] as const)('cancels verification and no further writes follow %s', async action => {
    const { wrapper, submit, portal, select } = await open()
    await select()
    await submit().trigger('click')
    await flushPromises()
    expect(api.overviewUpgrade).toHaveBeenCalledOnce()
    if (action === 'stop') {
        const footerButton = () => wrapper.get<HTMLButtonElement>('.modal-actions .btn-secondary')
        expect(wrapper.findAll('.modal-actions button')).toHaveLength(2)
        expect(wrapper.find('header .btn').exists()).toBe(false)
        expect(footerButton().text()).toBe('中止队列')
        expect(footerButton().element.disabled).toBe(false)
        await footerButton().trigger('click')
        await flushPromises()
        expect(wrapper.get('li:nth-child(2)').text()).toContain('已停止等待')
        expect(wrapper.get('li:first-child').text()).toContain('未执行')
        expect(footerButton().text()).toBe('关闭')
    } else {
        portal.clearAuth()
        await wrapper.vm.$nextTick()
    }
    await vi.advanceTimersByTimeAsync(6000)
    expect(api.overviewUpgrade).toHaveBeenCalledOnce()
    expect(api.overviewCurrentVersion).not.toHaveBeenCalled()
    expect(vi.mocked(api.overviewUpgrade).mock.calls[0][0].aborted).toBe(true)
})

it.each(['', agents[1].id])('checks only the row requested, including the empty center ID (%s)', async id => {
    const { wrapper, submit } = await open(id)
    expect(api.overviewVersion).toHaveBeenCalledExactlyOnceWith(expect.any(AbortSignal), id)
    expect(wrapper.findAll('li')).toHaveLength(1)
    expect(wrapper.findAll('li input:checked')).toHaveLength(1)
    expect(submit().element.disabled).toBe(false)
    expect(api.overviewUpgrade).not.toHaveBeenCalled()
    await submit().trigger('click')
    await flushPromises()
    expect(api.overviewUpgrade).toHaveBeenCalledExactlyOnceWith(expect.any(AbortSignal), id)
    expect(wrapper.get('.modal-actions .btn-secondary').text()).toBe('停止等待')
    await vi.advanceTimersByTimeAsync(3000)
    expect(wrapper.find('.modal-actions .btn-primary').exists()).toBe(id === '')
})

it('rejects a mixed release selection and does not include a node already up to date', async () => {
    vi.mocked(api.overviewVersion)
        .mockResolvedValueOnce({ success: true, payload: version })
        .mockResolvedValueOnce({ success: true, payload: { ...version, latest: '1.2.0' } })
        .mockResolvedValueOnce({ success: true, payload: { ...version, hasUpdate: false, current: 'v1.1.0' } })
    const { wrapper, submit } = await open()
    expect(wrapper.get<HTMLInputElement>('li input[aria-label="two"]').element.disabled).toBe(true)
    await wrapper.get('li input[aria-label="one"]').setValue(true)
    await wrapper.get('li input[aria-label="three"]').setValue(true)
    expect(wrapper.get('[role="alert"]').text()).toContain('目标版本不同')
    expect(submit().element.disabled).toBe(true)
    expect(api.overviewUpgrade).not.toHaveBeenCalled()
})
