<script lang="ts">
import type { Message } from '@ag-ui/core'
import { CopilotChatAssistantMessage, CopilotChatMessageView } from '@copilotkit/vue'
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { groupAssistantProcesses, toolMessageResults } from '@/helper/copilot/messages'

import MessageProcess from '@/component/copilot/message-process.vue'

@Component({ components: { CopilotChatAssistantMessage, CopilotChatMessageView, MessageProcess }, expose: [] })
class MessageList extends Vue {
    @Prop({ type: Array, required: true }) readonly messages!: Message[]
    @Prop({ type: Boolean, required: true }) readonly isRunning!: boolean

    // 按回复分组的执行过程
    get processes() {
        return groupAssistantProcesses(this.messages, this.isRunning)
    }

    // 各工具调用的结果
    get toolResults() {
        return toolMessageResults(this.messages)
    }

    // 是否有尚未给出回答的执行过程
    get showingProgress() {
        return [...this.processes.values()].some(process => process.active && !process.hasAnswer)
    }
}

export default toNative(MessageList)
</script>

<template>
  <CopilotChatMessageView :messages="messages" :is-running="isRunning">
    <template #assistant-message="{ message }">
      <MessageProcess
        v-if="processes.get(message.id)?.id === message.id"
        :process="processes.get(message.id)!"
        :messages="messages"
        :results="toolResults"
      />
      <CopilotChatAssistantMessage
        v-else-if="!processes.has(message.id)"
        :message="message"
        :messages="messages"
        :is-running="isRunning"
      />
      <!-- 空插槽会触发上游的默认消息渲染，保留隐藏元素以显式覆盖回退。 -->
      <span v-else hidden aria-hidden="true"></span>
    </template>
    <template v-if="showingProgress" #cursor>
      <span class="sr-only" role="status">{{ $t('进行中') }}</span>
    </template>
  </CopilotChatMessageView>
</template>
