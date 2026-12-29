import { AxiosError } from 'axios'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { inspectUpgrade, runNodeUpgrade } from '@/helper/upgrade'
import api from '@/service/api'
import type { BootstrapData, DockerContainerInfo } from '@/service/types'

vi.unmock('@/service/api')

const id = 'agent00001'
const version = { current: 'v1.0.0', latest: '1.1.0', release: '', hasUpdate: true, updaterImage: 'rehiy/docker-updater:latest' }
const self: DockerContainerInfo = {
    id: 'ab1234567890', name: 'isrvd-agent', image: 'isrvd:slim', isSelf: true, ports: [], state: 'running', status: '', created: 0,
}
const granted = () => true
const signal = new AbortController().signal
const probe = (docker: boolean) => ({ success: true, payload: { probe: { docker } } as BootstrapData })

beforeEach(() => {
    vi.useFakeTimers()
    vi.spyOn(api, 'overviewVersion').mockResolvedValue({ success: true, payload: version })
    vi.spyOn(api, 'nodeUpgradeProbe').mockResolvedValue(probe(false))
    vi.spyOn(api, 'nodeContainerList').mockResolvedValue({ success: true, payload: [self] })
    vi.spyOn(api, 'dockerContainerCreate').mockResolvedValue({ success: true })
    vi.spyOn(api, 'overviewUpgrade').mockResolvedValue({ success: true })
    vi.spyOn(api, 'overviewCurrentVersion').mockResolvedValue({ success: true, payload: { ...version, current: 'v1.1.0' } })
})

afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
})

it('requires the correct grants and never switches to a binary on a failed Docker lookup', async () => {
    expect((await inspectUpgrade(id, signal, () => false)).status).toBe('denied')
    vi.mocked(api.nodeUpgradeProbe).mockResolvedValue(probe(true))
    expect((await inspectUpgrade(id, signal, () => false)).status).toBe('denied')
    expect(api.nodeContainerList).not.toHaveBeenCalled()
    expect((await inspectUpgrade(id, signal, key => key.startsWith('GET'))).status).toBe('denied')
    vi.mocked(api.nodeContainerList).mockRejectedValueOnce(new Error('engine unavailable'))
    await expect(inspectUpgrade(id, signal, granted)).rejects.toThrow('engine unavailable')
    vi.mocked(api.nodeContainerList).mockResolvedValueOnce({ success: true, payload: [{ ...self, isSwarm: true }] })
    expect((await inspectUpgrade(id, signal, granted)).status).toBe('unsupported')
    vi.mocked(api.overviewVersion).mockResolvedValueOnce({ success: true, payload: { ...version, updaterImage: 'untrusted.example/image' } })
    expect((await inspectUpgrade(id, signal, granted)).status).toBe('unsupported')
    expect(api.overviewUpgrade).not.toHaveBeenCalled()
    expect(api.dockerContainerCreate).not.toHaveBeenCalled()
})

it('submits a Docker update to the inspected node and verifies the exact target', async () => {
    vi.mocked(api.nodeUpgradeProbe).mockResolvedValue(probe(true))
    const plan = await inspectUpgrade(id, signal, granted)
    const run = runNodeUpgrade(id, plan, signal, granted, vi.fn())
    await vi.advanceTimersByTimeAsync(3001)
    expect(await run).toBe('done')
    expect(api.overviewUpgrade).not.toHaveBeenCalled()
    expect(api.dockerContainerCreate).toHaveBeenCalledExactlyOnceWith({
        name: 'isrvd-upgrade-' + self.id, image: version.updaterImage, autoRemove: true, cmd: [self.name],
        volumes: [{ type: 'bind', hostPath: '/var/run/docker.sock', containerPath: '/var/run/docker.sock', readOnly: false }],
    }, signal, true, id)
    expect(api.overviewCurrentVersion).toHaveBeenCalledWith(signal, expect.any(Number), id)
})

it('aborts before submission if the target, deployment or permissions changed', async () => {
    const plan = await inspectUpgrade(id, signal, granted)
    vi.mocked(api.overviewVersion).mockResolvedValueOnce({ success: true, payload: { ...version, latest: '1.2.0' } })
    expect(await runNodeUpgrade(id, plan, signal, granted, vi.fn())).toBe('changed')
    expect(await runNodeUpgrade(id, plan, signal, () => false, vi.fn())).toBe('changed')
    vi.mocked(api.nodeUpgradeProbe).mockResolvedValue(probe(true))
    expect(await runNodeUpgrade(id, plan, signal, granted, vi.fn())).toBe('changed')
    const docker = await inspectUpgrade(id, signal, granted)
    vi.mocked(api.nodeContainerList).mockResolvedValueOnce({ success: true, payload: [{ ...self, id: 'cf1234567890' }] })
    expect(await runNodeUpgrade(id, docker, signal, granted, vi.fn())).toBe('changed')
    expect(api.overviewUpgrade).not.toHaveBeenCalled()
    expect(api.dockerContainerCreate).not.toHaveBeenCalled()
})

it('polls through disconnects without repeating the write or accepting a different release', async () => {
    const plan = await inspectUpgrade(id, signal, granted)
    const disconnect = new AxiosError('disconnected', 'ERR_NETWORK')
    vi.mocked(api.overviewUpgrade).mockRejectedValueOnce(disconnect)
    vi.mocked(api.overviewCurrentVersion).mockRejectedValueOnce(disconnect)
        .mockResolvedValueOnce({ success: true, payload: version })
        .mockResolvedValueOnce({ success: true, payload: { ...version, current: '1.0.1' } })
    const run = runNodeUpgrade(id, plan, signal, granted, vi.fn())
    await vi.advanceTimersByTimeAsync(9100)
    expect(await run).toBe('changed')
    expect(api.overviewUpgrade).toHaveBeenCalledExactlyOnceWith(signal, id)
    expect(api.overviewCurrentVersion).toHaveBeenCalledTimes(3)
})

it('stops polling after the five minute budget', async () => {
    const plan = await inspectUpgrade(id, signal, granted)
    vi.mocked(api.overviewCurrentVersion).mockResolvedValue({ success: true, payload: version })
    const run = runNodeUpgrade(id, plan, signal, granted, vi.fn())
    await vi.advanceTimersByTimeAsync(300_000)
    expect(await run).toBe('timeout')
    expect(api.overviewUpgrade).toHaveBeenCalledOnce()
    expect(vi.getTimerCount()).toBe(0)
})
