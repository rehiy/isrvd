<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

@Component
class NotificationManager extends Vue {
    portal = usePortal()

    // ─── 方法 ───
    notificationIcon(type: string) {
        return type === 'error' ? 'fa-circle-exclamation' : 'fa-circle-check'
    }
}

export default toNative(NotificationManager)
</script>

<template>
  <Teleport to="body">
    <div v-if="portal.notifications.length" class="fixed top-4 left-4 right-4 sm:top-6 sm:left-auto sm:right-6 sm:max-w-lg z-[9999] space-y-3">
      <TransitionGroup
        enter-active-class="transition duration-300 ease-out motion-reduce:transition-none"
        enter-from-class="opacity-0 translate-x-4"
        enter-to-class="opacity-100 translate-x-0"
        leave-active-class="transition duration-200 ease-in motion-reduce:transition-none"
        leave-from-class="opacity-100 translate-x-0"
        leave-to-class="opacity-0 translate-x-4"
      >
        <div v-for="item in portal.notifications" :key="item.id" :data-type="item.type" class="notification">
          <div class="row-icon" aria-hidden="true">
            <i :class="['fas', notificationIcon(item.type)]"></i>
          </div>
          <span :role="item.type === 'error' ? 'alert' : 'status'" class="min-w-0 flex-1 font-medium wrap-anywhere">{{ item.message }}<span v-if="item.count > 1" class="badge-xs ml-1.5 font-semibold tabular-nums">×{{ item.count }}</span></span>
          <button type="button" :aria-label="$t('关闭')" class="btn-icon-sm" @click="portal.clearNotification(item.id)">
            <i class="fas fa-times" aria-hidden="true"></i>
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>
