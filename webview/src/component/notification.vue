<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

// 类型 → 图标；未登记的类型按成功处理
const ICONS: Record<string, string> = { error: 'fa-circle-exclamation', warning: 'fa-triangle-exclamation' }

@Component
class NotificationManager extends Vue {
    portal = usePortal()

    // ─── 方法 ───
    // 通知类型对应的图标
    notificationIcon(type: string) {
        return ICONS[type] ?? 'fa-circle-check'
    }

    // 错误与警告需要立即播报，其余为状态提示
    notificationRole(type: string) {
        return type in ICONS ? 'alert' : 'status'
    }
}

export default toNative(NotificationManager)
</script>

<template>
  <Teleport to="body">
    <div v-if="portal.notifications.length" class="notification-stack">
      <TransitionGroup name="notification">
        <div v-for="item in portal.notifications" :key="item.id" :data-type="item.type" class="notification">
          <div class="notification-icon">
            <div class="row-icon" aria-hidden="true">
              <i :class="['fas', notificationIcon(item.type)]"></i>
            </div>
            <span v-if="item.count > 1" class="notification-count">{{ item.count > 99 ? '99+' : item.count }}</span>
          </div>
          <span :role="notificationRole(item.type)" class="notification-message">{{ item.message }}</span>
          <button type="button" :aria-label="$t('关闭')" class="btn-icon-sm" @click="portal.clearNotification(item.id)">
            <i class="fas fa-times" aria-hidden="true"></i>
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>
