<script lang="ts">
import { Component, Vue, toNative } from 'vue-facing-decorator'

import { getThemeMode, setThemeMode, THEME_META, THEME_MODES, type ThemeMode } from '@/helper/theme'

import Dropdown from '@/component/dropdown.vue'

/**
 * 主题切换：头部独立下拉，与语言切换、用户菜单保持一致的“图标 + 下拉指示”。
 * 触发按钮固定为“半明半暗”图标（不随模式变化，避免字形宽窄不一），面板列出 浅色 / 深色 / 跟随系统。
 */
@Component({
    components: { Dropdown }
})
class ThemeSwitch extends Vue {
    // ─── 数据属性 ───
    open = false
    mode: ThemeMode = getThemeMode()
    modes = THEME_MODES.map(code => ({ code, ...THEME_META[code] }))

    // ─── 方法 ───
    // 切换主题
    select(mode: ThemeMode) {
        setThemeMode(mode)
        this.mode = mode
        this.open = false
    }
}

export default toNative(ThemeSwitch)
</script>

<template>
  <Dropdown v-model:open="open" placement="bottom" align="right" :close-on-click="true">
    <template #trigger="{ toggle }">
      <button type="button" class="btn btn-ghost header-btn" :title="$t('切换主题')" :aria-label="$t('切换主题')" :aria-expanded="open" @click="toggle">
        <i class="fas fa-circle-half-stroke w-4 text-center" aria-hidden="true"></i>
        <i class="fas fa-chevron-down header-btn-caret hidden sm:inline" :class="{ 'rotate-180': open }" aria-hidden="true"></i>
      </button>
    </template>

    <button
      v-for="item in modes"
      :key="item.code"
      type="button"
      class="dropdown-item"
      :class="{ 'dropdown-item-active': item.code === mode }"
      @click="select(item.code)"
    >
      <i :class="item.icon" class="w-4 text-center" aria-hidden="true"></i>
      <span>{{ $t(item.label) }}</span>
      <i v-if="item.code === mode" class="fas fa-check text-xs ml-auto" aria-hidden="true"></i>
    </button>
  </Dropdown>
</template>
