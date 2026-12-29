<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import Dropdown from '@/component/dropdown.vue'

@Component({
  components: { Dropdown }
})
class UserMenu extends Vue {
  portal = usePortal()

  // ─── 数据属性 ───
  menuOpen = false

  // Passkey 入口：功能已启用且具备查看权限时显示
  get showPasskeyEntry() { return this.portal.passkeyEnabled && this.portal.hasPerm('GET /api/account/passkey/credentials') }

  // ─── 方法 ───
  handleLogout() {
    void this.portal.logout()
  }
}

export default toNative(UserMenu)
</script>

<template>
  <!-- header 认证模式：仅显示用户名，无下拉菜单（语言切换在头部独立下拉） -->
  <div v-if="portal.authMode === 'header'" class="px-2 py-2 text-sm font-medium text-slate-500 flex items-center gap-2 cursor-default select-none" :title="portal.username || $t('未登录')">
    <i class="far fa-circle-user w-4 text-center" aria-hidden="true"></i>
    <span class="hidden sm:inline">{{ portal.username }}</span>
  </div>

  <!-- jwt 认证模式：用户名 + 下拉菜单 -->
  <Dropdown v-else v-model:open="menuOpen" placement="bottom" align="right" :close-on-click="true" max-height="320px">
    <template #trigger="{ toggle }">
      <button class="btn btn-ghost header-btn" :title="$t('用户')" :aria-label="$t('用户')" :aria-expanded="menuOpen" @click="toggle">
        <i class="far fa-circle-user w-4 text-center" aria-hidden="true"></i>
        <i class="fas fa-chevron-down header-btn-caret hidden sm:inline" :class="{ 'rotate-180': menuOpen }"></i>
      </button>
    </template>

    <div class="flex items-center gap-3 px-4 py-3 text-sm font-medium text-slate-700 border-b border-slate-100 break-all max-w-64">
      <i class="far fa-circle-user"></i>
      <span class="min-w-0">{{ portal.username || $t('未登录') }}</span>
    </div>

    <!-- 账户设置 -->
    <router-link to="/account/password" class="dropdown-item" @click="menuOpen = false">
      <i class="fas fa-lock"></i>
      {{ $t('账号安全') }}
    </router-link>
    <router-link v-if="showPasskeyEntry" to="/account/passkeys" class="dropdown-item" @click="menuOpen = false">
      <i class="fas fa-fingerprint"></i>
      Passkey
    </router-link>
    <router-link to="/account/apikey" class="dropdown-item" @click="menuOpen = false">
      <i class="fas fa-key"></i>
      {{ $t('API 令牌') }}
    </router-link>

    <!-- 分割线 -->
    <div class="border-t border-slate-100 my-1"></div>

    <!-- 注销选项 -->
    <button class="dropdown-item dropdown-item-danger" @click="handleLogout">
      <i class="fas fa-sign-out-alt"></i>
      {{ $t('退出') }}
    </button>
  </Dropdown>
</template>
