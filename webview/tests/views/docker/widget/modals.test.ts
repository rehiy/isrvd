import { DOMWrapper, flushPromises, mount } from '@vue/test-utils'
import { load } from 'js-yaml'
import { createPinia } from 'pinia'
import { describe, expect, it, vi } from 'vitest'

import api from '@/service/api'

import ContainerCreateModal from '@/views/docker/widget/container-create-modal.vue'
import ContainerTabs from '@/views/docker/widget/container-tabs.vue'
import ImageBuildModal from '@/views/docker/widget/image-build-modal.vue'
import RegistryPushModal from '@/views/docker/widget/registry-push-modal.vue'
import { expectVueComponents } from '../../../support/component'

vi.mock('@/service/api', () => ({
    default: { dockerImageList: vi.fn(), dockerNetworkList: vi.fn(), composeDockerDeploy: vi.fn() },
}))

describe('views/docker/widget', () => {
    it('exports docker shared widgets', () => {
        expectVueComponents([ContainerCreateModal, ContainerTabs, ImageBuildModal, RegistryPushModal])
    })

    it.each([
        ['echo "hello world"', ['echo', 'hello world']],
        ['curl https://example.test/?a=1&b=2', ['curl', 'https://example.test/?a=1&b=2']],
        ['curl ${ISRVD_TEST_TARGET_URL} --header "X-Label: hello world"', ['curl', '${ISRVD_TEST_TARGET_URL}', '--header', 'X-Label: hello world']],
        ['echo a|b c;d 2>out <in', ['echo', 'a|b', 'c;d', '2>out', '<in']],
        [String.raw`echo 'a & b' "c | d" e\ f ""`, ['echo', 'a & b', 'c | d', 'e f', '']],
        [String.raw`echo --path="C:\new\two words" --pattern=\d+ \\example\share` + '\\',
            ['echo', String.raw`--path=C:\new\two words`, String.raw`--pattern=\d+`, '\\\\example\\share\\']],
        [String.raw`echo --path="C:\two words\\" "say \"hello\""`, ['echo', '--path=C:\\two words\\', 'say "hello"']],
        ['sh -c "echo hello; echo world"', ['sh', '-c', 'echo hello; echo world']],
        ['echo $(a) `b` c&d', ['echo', '$(a)', '`b`', 'c&d']],
        ["echo ${LABEL:-${FALLBACK:-don't split}} $${LABEL O'Reilly", ['echo', "${LABEL:-${FALLBACK:-don't split}}", '$${LABEL', "O'Reilly"]],
        ['echo "unclosed', null],
        ['   ', undefined],
    ])('requires an image and submits command %j with a fractional CPU limit', async (command, expected) => {
        vi.spyOn(api, 'dockerImageList').mockResolvedValue({ success: true, payload: [] })
        vi.spyOn(api, 'dockerNetworkList').mockResolvedValue({ success: true, payload: [] })
        const deploy = vi.spyOn(api, 'composeDockerDeploy').mockResolvedValue({ success: true })
        const wrapper = mount(ContainerCreateModal, {
            attachTo: document.body,
            global: { plugins: [createPinia()], mocks: { $t: (key: string) => key } },
        })
        try {
            wrapper.vm.show()
            await flushPromises()
            const dialog = new DOMWrapper(document.body).get('[role="dialog"]')
            const confirm = dialog.get<HTMLButtonElement>('button[form][type="submit"]').element
            await dialog.get('input[placeholder="请输入容器名称"]').setValue('example')
            const image = dialog.get<HTMLInputElement>('input[role="combobox"]')
            expect(image.element.labels?.[0]?.textContent).toContain('镜像')
            expect(image.attributes('aria-label')).toBeUndefined()
            confirm.click()
            expect(deploy).not.toHaveBeenCalled()

            await image.setValue('alpine:3')
            await dialog.get('button.form-disclosure').trigger('click')
            await dialog.get('input[placeholder="请输入启动命令"]').setValue(command)
            const cpu = dialog.get<HTMLInputElement>('input[placeholder="请输入 CPU 限制（核心数）"]')
            await cpu.setValue('0.25')
            expect(cpu.element.validity.stepMismatch).toBe(false)
            confirm.click()
            if (expected === null) {
                expect(deploy).not.toHaveBeenCalled()
                return
            }
            expect(deploy).toHaveBeenCalledExactlyOnceWith({ content: expect.stringContaining('cpus: 0.25') })
            const services = load(deploy.mock.calls[0][0].content) as { services: { example: { command?: string[] } } }
            expect(services.services.example.command).toEqual(expected)
            await flushPromises()
        } finally {
            wrapper.unmount()
            vi.restoreAllMocks()
        }
    })
})
