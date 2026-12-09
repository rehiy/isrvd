import { describe, it, vi } from 'vitest'

vi.mock('@copilotkit/vue', () => ({
    CopilotChatConfigurationProvider: { render: () => null },
    CopilotKitProvider: { render: () => null },
    CopilotSidebar: { render: () => null },
    useCopilotAction: () => undefined,
    useCopilotReadable: () => undefined,
    useFrontendTool: () => undefined
}))

import ApiCard from '@/component/copilot/api-card.vue'
import Chat from '@/component/copilot/chat.vue'
import Copilot from '@/component/copilot/index.vue'
import InspectorButton from '@/component/copilot/inspector-button.vue'
import { expectVueComponents } from '../../support/component'

describe('component/copilot', () => {
    it('exports renderable components', () => {
        expectVueComponents([ApiCard, Chat, Copilot, InspectorButton])
    })
})
