<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

@Component
class NotificationManager extends Vue {
    portal = usePortal()

    // ─── 方法 ───
    notificationStyle(type: string) {
        return type === 'error'
            ? 'bg-red-500 text-white shadow-lg shadow-red-500/30'
            : 'bg-emerald-500 text-white shadow-lg shadow-emerald-500/30'
    }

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
        <div v-for="item in portal.notifications" :key="item.id" :role="item.type === 'error' ? 'alert' : 'status'" :class="['flex items-center px-5 py-4 rounded-xl min-w-0 sm:min-w-80 motion-safe:animate-slide-down', notificationStyle(item.type)]">
          <div class="row-icon bg-white/20 mr-3">
            <i :class="['fas', notificationIcon(item.type)]"></i>
          </div>
          <span class="flex-1 min-w-0 break-words font-medium">{{ item.message }}<span v-if="item.count > 1" class="ml-1.5 inline-block rounded-full bg-white/25 px-2 text-xs font-semibold tabular-nums">×{{ item.count }}</span></span>
          <button type="button" :aria-label="$t('关闭')" class="btn-icon-sm text-white! hover:text-white! hover:bg-white/20!" @click="portal.clearNotification(item.id)">
            <i class="fas fa-times"></i>
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>
