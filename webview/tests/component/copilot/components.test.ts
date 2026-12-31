import { HttpAgent } from '@ag-ui/client'
import { EventType } from '@ag-ui/core'
import type { RunAgentInput } from '@ag-ui/core'
import { CopilotKitProvider } from '@copilotkit/vue'
import { flushPromises, mount } from '@vue/test-utils'
import { AxiosError, AxiosHeaders } from 'axios'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'
import { h, reactive } from 'vue'
import { RouterView, createMemoryHistory, createRouter } from 'vue-router'

import { usePortal } from '@/stores'

import { executeCopilotAPI, httpError } from '@/helper/copilot/api'

vi.mock('@/helper/copilot/api', async importOriginal => ({
    ...await importOriginal<typeof import('@/helper/copilot/api')>(),
    previewCopilotAPICall: () => ({ method: 'PUT', path: '/fixture', summary: 'Fixture', query: {}, body: { enabled: true, password: 'fixture-secret' } }),
    executeCopilotAPI: vi.fn()
}))

import Chat from '@/component/copilot/chat.vue'
import Copilot from '@/component/copilot/index.vue'
import InspectorButton from '@/component/copilot/inspector-button.vue'
import ToolCard from '@/component/copilot/tool-card.vue'
import ToolProgress from '@/component/copilot/tool-progress.vue'
import { WsTerminal } from '@/component/terminal'
import ContainerExec from '@/views/docker/container-exec.vue'
import Shell from '@/views/local/shell.vue'
import SSHClient from '@/views/ssh/client.vue'

import { expectVueComponents } from '../../support/component'

describe('component/copilot', () => {
    it('exports renderable components', () => {
        expectVueComponents([ToolCard, Copilot, InspectorButton])
    })

    it('filters starter prompts, preserves the draft and stops a submitted request', async () => {
        const pinia = createPinia()
        const router = createRouter({ history: createMemoryHistory(), routes: [
            { path: '/overview', component: {}, meta: { title: '资源概览' } },
            { path: '/docker/containers', component: {}, meta: { title: '容器' } },
        ] })
        await router.push('/overview')
        const portal = usePortal(pinia)
        portal.locale = 'zh-Hans'
        portal.permissions = ['POST /api/copilot/agui', 'GET /api/docker/containers']
        const fetch = vi.fn((_url: string, { signal }: RequestInit) => new Promise<Response>((_, reject) => {
            signal?.addEventListener('abort', () => reject(signal.reason), { once: true })
        }))
        const agent = new HttpAgent({ url: '/fixture', fetch })
        const chat = mount({
            render: () => h(CopilotKitProvider, { selfManagedAgents: { default: agent } }, { default: () => h(Chat, { defaultOpen: true }) })
        }, {
            attachTo: document.body,
            global: { plugins: [pinia, router], mocks: { $t: (key: string) => key } }
        })
        try {
            const prompts = () => chat.findAll('section button')
            await vi.waitFor(() => expect(prompts()).toHaveLength(1))
            expect(chat.text()).toContain('资源概览')
            portal.serviceAvailability.docker = true
            await router.push('/docker/containers')
            await flushPromises()
            expect(prompts().map(button => button.text())).toEqual(['这个页面可以做什么？', '检查有没有异常的容器'])
            expect(chat.get('[data-testid="copilot-chat-input-shell"]').text()).toContain('容器')

            const autofillAttrs = { 'data-1p-ignore': '', autocomplete: 'off' }
            const input = chat.get('textarea')
            expect(input.attributes()).toMatchObject(autofillAttrs)
            await input.setValue('只读检查')
            await prompts()[1].trigger('click')
            await flushPromises()
            expect(document.activeElement).toBe(input.element)
            expect(input.element.value).toBe('只读检查\n检查有没有异常的容器')
            portal.copilot.toggleSidebar()
            await flushPromises()
            portal.copilot.toggleSidebar()
            await flushPromises()
            expect(chat.get('textarea').element.value).toBe('只读检查\n检查有没有异常的容器')
            expect(fetch).not.toHaveBeenCalled()

            const send = () => chat.get<HTMLButtonElement>('[data-testid="copilot-chat-input-send"]')
            await send().trigger('click')
            await vi.waitFor(() => expect(fetch).toHaveBeenCalledOnce())
            expect(chat.get('textarea').attributes()).toMatchObject(autofillAttrs)
            expect(chat.get('textarea').element.value).toBe('')
            expect(send().attributes('aria-label')).toBe('停止')
            await send().trigger('click')
            await vi.waitFor(() => expect(fetch.mock.calls[0][1].signal?.aborted).toBe(true))
            await vi.waitFor(() => expect(send().attributes('aria-label')).toBe('发送'))
            expect(send().element.disabled).toBe(true)
        } finally {
            chat.unmount()
        }
    })

    it.each([
        { path: '/local/shell', target: '/local/shell', name: 'local-shell', permission: 'GET /api/shell', component: Shell },
        { path: '/docker/container/:id/exec', target: '/docker/container/c1/exec', name: 'docker-container-exec', permission: 'GET /api/docker/container/:id/exec', component: ContainerExec },
    ])('executes only confirmed commands and returns results on $name', async ({ path, name, target, permission, component }) => {
        const pinia = createPinia()
        const router = createRouter({ history: createMemoryHistory(), routes: [
            { path, name, component },
            { path: '/ssh/host/:id', name: 'ssh-client', component: SSHClient },
        ] })
        await router.push(target)
        const portal = usePortal(pinia)
        portal.locale = 'zh-Hans'
        portal.serviceAvailability.docker = true
        portal.permissions = [permission]
        const submit = vi.spyOn(WsTerminal.prototype, 'executeCommandAndObserve').mockResolvedValue(undefined)
        const inputRevision = vi.spyOn(WsTerminal.prototype, 'inputRevision', 'get').mockReturnValue(0)
        let completeCommand!: (result: { exitCode: number; output: string } | undefined) => void
        const tracks = vi.spyOn(WsTerminal.prototype, 'tracksCommands', 'get').mockReturnValue(true)
        const track = vi.spyOn(WsTerminal.prototype, 'executeCommandAndWait').mockImplementation((_command, signal) =>
            new Promise(resolve => {
                const cancel = () => completeCommand(undefined)
                completeCommand = result => {
                    signal.removeEventListener('abort', cancel)
                    resolve(result)
                }
                signal.addEventListener('abort', cancel, { once: true })
            }))
        const readOutput = vi.spyOn(WsTerminal.prototype, 'readOutput').mockReturnValue('visible output')
        let active = true
        const connected = reactive(new WeakSet<WsTerminal>())
        const connect = vi.spyOn(WsTerminal.prototype, 'connect').mockImplementation(function (this: WsTerminal) {
            connected.add(this)
        })
        vi.spyOn(WsTerminal.prototype, 'disconnect').mockImplementation(function (this: WsTerminal) {
            connected.delete(this)
        })
        vi.spyOn(WsTerminal.prototype, 'connected', 'get').mockImplementation(function (this: WsTerminal) {
            return connected.has(this)
        })
        vi.spyOn(WsTerminal.prototype, 'active', 'get').mockImplementation(function (this: WsTerminal) {
            return active && connected.has(this)
        })
        const global = { plugins: [pinia, router], mocks: { $t: (key: string) => key } }
        const page = mount(RouterView, { global: { ...global, stubs: { ContainerFilePanel: true, SftpPanel: true } } })
        const inputs: RunAgentInput[] = []
        let releaseAnswer!: () => void
        const waitForAnswer = new Promise<void>(resolve => { releaseAnswer = resolve })
        let requested: { target: string; command?: string; commands?: string[] } | { callRef: string; arguments?: string } | undefined
        const agent = new HttpAgent({ url: '/fixture', fetch: async (_url, options) => {
            const input = JSON.parse(String(options.body)) as RunAgentInput
            const { threadId, runId } = input
            inputs.push(input)
            const args = requested
            requested = undefined
            const last = input.messages[input.messages.length - 1]
            const answeringDiskQuery = last?.role === 'tool' && String(last.content).includes('82G available')
            if (answeringDiskQuery) {
                await waitForAnswer
            }
            const answer = answeringDiskQuery ? '根分区还剩 82 GB 可用空间。' : 'Fixture response'
            const events = [
                { type: EventType.RUN_STARTED, threadId, runId },
                ...(args ? [
                    { type: EventType.TOOL_CALL_START, toolCallId: runId, parentMessageId: runId, toolCallName: 'callRef' in args ? 'isrvd_mutation' : 'isrvd_terminal' },
                    { type: EventType.TOOL_CALL_ARGS, toolCallId: runId, delta: JSON.stringify(args) },
                    { type: EventType.TOOL_CALL_END, toolCallId: runId },
                ] : [
                    { type: EventType.TEXT_MESSAGE_START, messageId: runId, role: 'assistant' },
                    { type: EventType.TEXT_MESSAGE_CONTENT, messageId: runId, delta: answer },
                    { type: EventType.TEXT_MESSAGE_END, messageId: runId },
                ]),
                { type: EventType.RUN_FINISHED, threadId, runId },
            ]
            return new Response(events.map(event => `data: ${JSON.stringify(event)}\n\n`).join(''), { headers: { 'Content-Type': 'text/event-stream' } })
        } })
        const chat = mount({ render: () => h(CopilotKitProvider, { selfManagedAgents: { default: agent } }, { default: () => h(Chat) }) }, { global })
        const latestCompletedCard = () => chat.findAll('.copilot-tool-card[data-status="complete"]').slice(-1)[0]
        const send = async (value: string) => {
            const input = chat.get('textarea')
            await input.setValue(value)
            await input.trigger('keydown', { key: 'Enter' })
        }
        const result = () => {
            const results = inputs[inputs.length - 1]?.messages.filter(message => message.role === 'tool') ?? []
            return JSON.parse(String(results[results.length - 1]?.content)) as unknown
        }
        const sendTerminal = async (command?: string | string[], terminalTarget = target) => {
            await vi.waitFor(() => expect(chat.find('[data-testid="copilot-chat-input-send"] svg.lucide-square').exists()).toBe(false))
            const count = inputs.length
            requested = Array.isArray(command) ? { target: terminalTarget, commands: command } : { target: terminalTarget, command }
            await send(command === undefined ? '读取终端回显' : '终端请求')
            return count
        }
        const request = async (command: string | string[]) => {
            const count = await sendTerminal(command)
            await vi.waitFor(() => expect(inputs).toHaveLength(count + 1))
            const card = '.copilot-tool-card[data-status="executing"]'
            await vi.waitFor(() => expect(chat.find(`${card} pre`).exists()).toBe(true))
            const approval = chat.get(card)
            expect(approval.text()).toContain(target)
            const preview = approval.get('pre').text()
            const [cancel, approve] = approval.findAll<HTMLButtonElement>('button[data-slot="suggestion-pill"]')
            expect(approve?.text()).toBe('确认执行')
            expect(approval.classes()).toContain('not-prose')
            expect(approval.get('.copilot-tool-line .fa-triangle-exclamation + span').text()).toBe('请确认终端空闲，无未提交输入。')
            expect(approval.find('details').exists()).toBe(false)
            expect(cancel?.text()).toBe('取消')
            return { preview, approve: approve.element, cancel: cancel.element }
        }
        try {
            await vi.waitFor(() => expect(portal.copilot.sidebarReady).toBe(true))
            const original = portal.copilot.terminal
            expect(original?.target).toBe(target)
            expect(original?.adapter.active).toBe(true)
            portal.copilot.toggleSidebar()
            const pasteRequest = await request('df -h')
            expect(pasteRequest.preview).toBe('df -h')
            expect(submit).not.toHaveBeenCalled()
            expect(track).not.toHaveBeenCalled()
            expect(inputs).toHaveLength(1)
            pasteRequest.approve.click()
            pasteRequest.approve.click()
            await vi.waitFor(() => expect(chat.text()).toContain('等待终端命令结束'))
            expect(track).toHaveBeenCalledExactlyOnceWith('df -h', expect.any(AbortSignal))
            const executing = chat.get('.copilot-tool-card[data-status="executing"]')
            expect(executing.get('pre').text()).toBe('df -h')
            expect(executing.text()).toContain(target)
            expect(executing.find('.fa-triangle-exclamation').exists()).toBe(false)
            expect(executing.get('.copilot-tool-line .fa-shield-halved + span').text()).toBe('请确认终端空闲，无未提交输入。')
            expect(executing.find('details').exists()).toBe(false)
            expect(executing.find('button[data-slot="suggestion-pill"]').exists()).toBe(false)
            expect(inputs).toHaveLength(1)
            const progress = '.copilot-message-process [role="status"]'
            expect(chat.find(progress).exists()).toBe(false)
            completeCommand({ exitCode: 0, output: '82G available' })
            await vi.waitFor(() => expect(chat.get(progress).isVisible()).toBe(true))
            expect(chat.get(progress).text()).toBe('Copilot 正在处理结果…')
            expect(chat.get('.copilot-tool-card[data-status="complete"]').text()).toContain('退出码：0')
            expect(chat.text()).not.toContain('根分区还剩 82 GB 可用空间。')
            releaseAnswer()
            await vi.waitFor(() => expect(chat.text()).toContain('根分区还剩 82 GB 可用空间。'))
            expect(chat.find(progress).exists()).toBe(false)
            expect(chat.get('.copilot-message-process > button').text()).toContain('流程已结束')
            expect(inputs).toHaveLength(2)
            expect(inputs[1].threadId).toBe(inputs[0].threadId)
            const systemContext = inputs[1].context.find(item => item.description === 'iSrvd 助手系统提示')
            expect(systemContext?.value).toContain('收到工具结果后继续原任务')
            expect(inputs[1].messages.filter(message => message.role === 'user')).toEqual(inputs[0].messages.filter(message => message.role === 'user'))
            expect(result()).toMatchObject({ success: true, exitCode: 0, output: '82G available' })
            const completed = chat.get('.copilot-tool-card[data-status="complete"]')
            expect(completed.get('.item-title-sm').text()).toBe('命令已结束')
            expect(completed.text()).toContain('退出码：0')
            expect(completed.get('pre').text()).toBe('df -h')
            expect(completed.text()).toContain(target)
            expect(completed.get('.copilot-tool-line .fa-shield-halved + span').text()).toBe('请确认终端空闲，无未提交输入。')
            expect(completed.find('details').exists()).toBe(false)
            expect(completed.find('.fa-triangle-exclamation').exists()).toBe(false)
            expect(chat.text()).not.toContain('82G available')
            expect(chat.find('.copilot-tool-card button[data-slot="suggestion-pill"]').exists()).toBe(false)

            const canceled = await request('pwd')
            const cancelRun = inputs.length
            canceled.cancel.click()
            await vi.waitFor(() => expect(inputs).toHaveLength(cancelRun + 1))
            expect(result()).toEqual({ success: false, canceled: true, message: '用户取消了操作' })
            const canceledCard = latestCompletedCard()
            expect(canceledCard.get('pre').text()).toBe('pwd')
            expect(canceledCard.text()).toContain('用户取消了操作')
            expect(canceledCard.isVisible()).toBe(true)
            await vi.waitFor(() => expect(chat.findAll('.copilot-message-process > button').map(button => button.text())).toEqual([
                expect.stringContaining('流程已结束'), expect.stringContaining('含失败或取消记录'),
            ]))
            expect(track).toHaveBeenCalledTimes(1)

            readOutput.mockReturnValue('visible output\n-----BEGIN PRIVATE KEY-----\nfixture-only\n-----END PRIVATE KEY-----')
            const readRun = await sendTerminal()
            await vi.waitFor(() => expect(inputs).toHaveLength(readRun + 2))
            expect(result()).toEqual({ success: true, message: '已读取终端回显', output: 'visible output\n••••••' })
            expect(JSON.stringify(inputs)).not.toContain('fixture-only')
            await vi.waitFor(() => expect(chat.text()).toContain('已读取终端回显'))
            expect(chat.text()).not.toContain('visible output')
            expect(chat.find('.copilot-tool-card button[data-slot="suggestion-pill"]').exists()).toBe(false)
            expect(readOutput).toHaveBeenCalledTimes(1)

            const disconnected = await request('ls')
            active = false
            disconnected.approve.click()
            await vi.waitFor(() => expect(result()).toEqual({ success: false, message: '请先连接目标终端' }))
            active = true
            const stale = await request('ls')
            const staleRun = inputs.length
            inputRevision.mockReturnValue(1)
            stale.approve.click()
            await vi.waitFor(() => expect(inputs).toHaveLength(staleRun + 1))
            expect(result()).toEqual({ success: false, message: '终端输入或连接已变化，命令未发送，请重新请求。' })
            expect(track).toHaveBeenCalledTimes(1)

            portal.permissions = []
            const deniedRun = await sendTerminal()
            await vi.waitFor(() => expect(inputs).toHaveLength(deniedRun + 2))
            expect(result()).toEqual({ success: false, message: '请先连接目标终端' })
            portal.permissions = [permission]
            const wrongTargetRun = await sendTerminal(undefined, '/other-terminal')
            await vi.waitFor(() => expect(inputs).toHaveLength(wrongTargetRun + 2))
            expect(result()).toEqual({ success: false, message: '请先连接目标终端' })
            expect(readOutput).toHaveBeenCalledTimes(1)

            const batch = ['pwd && ls', 'false', 'ls -a']
            tracks.mockReturnValue(false)
            const unsupportedRun = await sendTerminal(batch)
            await vi.waitFor(() => expect(inputs).toHaveLength(unsupportedRun + 2))
            expect(result()).toMatchObject({ success: false, message: '当前终端不支持结果追踪，无法逐条执行多条命令。' })
            expect(submit).not.toHaveBeenCalled()
            const single = await request(batch[0])
            const singleRun = inputs.length
            single.approve.click()
            await vi.waitFor(() => expect(inputs).toHaveLength(singleRun + 1))
            expect(submit).toHaveBeenCalledExactlyOnceWith(batch[0], expect.any(AbortSignal))
            expect(result()).toEqual({ untracked: true, message: '命令已发送，执行结果未知。' })
            const sentCard = latestCompletedCard()
            expect(sentCard.get('.item-title-sm').text()).toBe('命令已发送')
            expect(sentCard.get('.copilot-tool-line .fa-circle-info + span').text()).toBe('执行结果未知。')
            expect(sentCard.text()).not.toContain('untracked')
            expect(sentCard.find('dl').exists()).toBe(false)
            expect(track).toHaveBeenCalledTimes(1)

            submit.mockResolvedValueOnce('first row\n-----BEGIN PRIVATE KEY-----\nfixture-only\n-----END PRIVATE KEY-----')
            const observed = await request('ls')
            const observedRun = inputs.length
            observed.approve.click()
            await vi.waitFor(() => expect(inputs).toHaveLength(observedRun + 1))
            expect(result()).toEqual({
                untracked: true, message: '已收集终端回显，未确认命令结束。', output: 'first row\n••••••',
            })
            const observedCard = latestCompletedCard()
            expect(observedCard.get('.item-title-sm').text()).toBe('已收集回显')
            expect(observedCard.findAll('.card-body > .copilot-tool-line').map(row => row.text())).toEqual([
                '请确认终端空闲，无未提交输入。',
                '本次未追踪退出码。',
            ])
            expect(observedCard.text()).not.toContain('退出码：')
            expect(observedCard.get('pre').text()).toBe('ls')
            expect(chat.text()).not.toContain('first row')
            portal.locale = 'en'
            await vi.waitFor(() => expect(latestCompletedCard().get('.fa-circle-info + span').text()).toBe(portal.t('本次未追踪退出码。')))
            portal.locale = 'zh-Hans'
            submit.mockClear()

            tracks.mockReturnValue(true)
            const batchRequest = await request(batch)
            const batchRun = inputs.length
            expect(batchRequest.preview).toBe(batch.join('\n'))
            expect(track).toHaveBeenCalledTimes(1)
            batchRequest.approve.click()
            await vi.waitFor(() => expect(track).toHaveBeenCalledTimes(2))
            expect(track).toHaveBeenLastCalledWith(batch[0], expect.any(AbortSignal))
            completeCommand({ exitCode: 0, output: 'first' })
            await vi.waitFor(() => expect(track).toHaveBeenCalledTimes(3))
            expect(track).toHaveBeenLastCalledWith(batch[1], expect.any(AbortSignal))
            completeCommand({ exitCode: 1, output: '' })
            await vi.waitFor(() => expect(inputs).toHaveLength(batchRun + 1))
            expect(result()).toMatchObject({ success: false, exitCode: 1, remaining: 1, results: [{ exitCode: 0, output: 'first' }, { exitCode: 1, output: '' }] })
            expect(track).toHaveBeenCalledTimes(3)

            const toolbarButton = () => page.get('.toolbar-desktop button')
            const replaced = await request('ls')
            const replacedRun = inputs.length
            replaced.approve.click()
            await vi.waitFor(() => expect(track).toHaveBeenCalledTimes(4))
            await toolbarButton().trigger('click')
            expect(portal.copilot.terminal).toBeNull()
            await toolbarButton().trigger('click')
            const replacement = portal.copilot.terminal
            expect(replacement?.adapter.active).toBe(true)
            expect(replacement?.adapter).not.toBe(original?.adapter)
            portal.copilot.unbindTerminal(original?.adapter ?? null)
            expect(portal.copilot.terminal).toBe(replacement)
            replaced.approve.click()
            await vi.waitFor(() => expect(inputs).toHaveLength(replacedRun + 1))
            expect(result()).toMatchObject({ canceled: true })

            const expired = await request('ls')
            const count = inputs.length
            if (component === Shell) {
                portal.clearAuth()
                expect(portal.copilot.terminal).toBeNull()
                portal.permissions = [permission]
                expect(portal.copilot.terminal).toBeNull()
            }
            await router.push('/ssh/host/h1')
            expired.approve.click()
            await vi.waitFor(() => expect(inputs).toHaveLength(count + 1))
            expect(result()).toMatchObject({ canceled: true })
            expect(connect).toHaveBeenCalledTimes(3)
            expect(portal.copilot.terminal).toBeNull()
            expect(submit).not.toHaveBeenCalled()
            expect(track).toHaveBeenCalledTimes(4)

            if (component === Shell) {
                const args = { callRef: 'fixture' }
                const response = { success: true, message: 'Fixture updated' }
                const execute = vi.mocked(executeCopilotAPI).mockResolvedValueOnce(response)
                await vi.waitFor(() => expect(chat.find('[data-testid="copilot-chat-input-send"] svg.lucide-square').exists()).toBe(false))
                requested = args
                await send('API 请求')
                const selector = '.copilot-tool-card[data-status="executing"]'
                await vi.waitFor(() => expect(chat.find(`${selector} button[data-slot="suggestion-pill"]`).exists()).toBe(true))
                const card = chat.get(selector)
                expect(card.text()).toContain('/fixture')
                const parameters = card.get('pre').text()
                expect(parameters).toContain('••••••')
                expect(card.text()).not.toContain('fixture-secret')
                expect(card.text()).not.toContain('Query')
                const [cancel, approve] = card.findAll<HTMLButtonElement>('button[data-slot="suggestion-pill"]')
                expect(cancel.text()).toBe('取消')
                expect(approve.text()).toBe('确认执行')
                expect(execute).not.toHaveBeenCalled()
                approve.element.click()
                approve.element.click()
                await vi.waitFor(() => expect(result()).toEqual(response))
                expect(execute).toHaveBeenCalledExactlyOnceWith(args, 'mutation')
                const completedApiCard = latestCompletedCard()
                expect(completedApiCard.text()).toContain('/fixture')
                expect(completedApiCard.text()).toContain('此请求会修改服务器状态，请确认后执行。')
                expect(completedApiCard.get('pre').text()).toBe(parameters)
                expect(completedApiCard.find('button[data-slot="suggestion-pill"]').exists()).toBe(false)
                execute.mockReset()
            }
        } finally {
            releaseAnswer()
            chat.unmount()
            page.unmount()
            vi.restoreAllMocks()
        }
    })

    it('preserves lookup target priority and handles incomplete progress results', async () => {
        const wrapper = mount(ToolProgress, {
            props: { label: '查阅接口文档', args: { path: '/fixture', tag: 'local', q: 'name' }, result: '{' },
            global: { mocks: { $t: (key: string) => key } },
        })
        try {
            expect(wrapper.get('.truncate').text()).toBe('/fixture')
            expect(wrapper.find('p').exists()).toBe(false)
            await wrapper.setProps({ args: { tag: 'local', q: 'name' }, result: JSON.stringify({ success: false, message: '文档不可用' }) })
            expect(wrapper.get('.truncate').text()).toBe('local')
            expect(wrapper.get('p').text()).toBe('文档不可用')
            await wrapper.setProps({ args: { q: 'name' }, result: { success: false, message: '' } })
            expect(wrapper.get('.truncate').text()).toBe('name')
            expect(wrapper.get('p').text()).toBe('请求失败')
        } finally {
            wrapper.unmount()
        }
    })

    it('keeps the localized API error in the inline Copilot result', () => {
        const headers = new AxiosHeaders()
        const config = { headers }
        const error = new AxiosError('Request failed with status code 503', undefined, config, undefined, {
            status: 503, statusText: 'Service Unavailable', config, headers,
            data: { success: false, message: 'OpenAPI 文档不可用' },
        })
        expect(httpError(error)).toMatchObject({ success: false, message: 'OpenAPI 文档不可用' })
    })

    it.each([
        { success: true, code: 0, icon: 'fa-circle-check', color: 'text-emerald-600' },
        { success: false, code: 2, icon: 'fa-circle-exclamation', color: 'text-red-600' },
    ])('uses the same compact status line for exit code $code', ({ success, code, icon, color }) => {
        const message = `退出码：${code}`
        const wrapper = mount(ToolCard, {
            props: { status: 'complete', result: { success, message } },
            global: { mocks: { $t: (key: string) => key } },
        })
        try {
            const result = wrapper.get('.card-body > p.copilot-tool-line')
            expect(result.get('span').text()).toBe(message)
            expect(result.get('i').classes()).toEqual(expect.arrayContaining([icon, color]))
            expect(result.classes()).not.toContain('border')
        } finally {
            wrapper.unmount()
        }
    })

    it('shows progress on the cancel button without changing labels or invoking the mutation', async () => {
        let finish!: () => void
        const promise = new Promise<void>(resolve => {
            finish = resolve
        })
        const approveAction = vi.fn()
        const wrapper = mount(ToolCard, {
            props: { status: 'executing', onApprove: approveAction, onCancel: () => promise },
            global: { mocks: { $t: (key: string) => key } }
        })
        try {
            const [cancel, approve] = wrapper.findAll('button[data-slot="suggestion-pill"]')
            await cancel.trigger('click')
            expect(cancel.text()).toBe('取消')
            expect(cancel.attributes('aria-busy')).toBe('true')
            expect(approve.text()).toBe('确认执行')
            expect(approve.attributes('aria-busy')).toBeUndefined()
            expect(approveAction).not.toHaveBeenCalled()
            finish()
            await flushPromises()
            expect(cancel.attributes('disabled')).toBeDefined()
            expect(approve.attributes('disabled')).toBeDefined()
        } finally {
            wrapper.unmount()
        }
    })

})
