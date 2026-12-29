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
    <div v-if="portal.notifications.length" class="notification-stack">
      <TransitionGroup name="notification">
        <div v-for="item in portal.notifications" :key="item.id" :data-type="item.type" class="notification">
          <div class="row-icon" aria-hidden="true">
            <i :class="['fas', notificationIcon(item.type)]"></i>
          </div>
          <span :role="item.type === 'error' ? 'alert' : 'status'" class="notification-message">{{ item.message }}<span v-if="item.count > 1" class="badge-xs notification-count">×{{ item.count }}</span></span>
          <button type="button" :aria-label="$t('关闭')" class="btn-icon-sm" @click="portal.clearNotification(item.id)">
            <i class="fas fa-times" aria-hidden="true"></i>
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>
