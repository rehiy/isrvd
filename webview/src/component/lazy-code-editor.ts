import { defineAsyncComponent, h } from 'vue'

import { useLocaleStore } from '@/stores/locale'

// 弹窗打开后才需要 CodeMirror 及其语言扩展。
export default defineAsyncComponent({
    loader: () => import('./code-editor.vue'),
    loadingComponent: () => h('div', { class: 'spinner-md', role: 'status' }),
    errorComponent: () => h('p', { class: 'text-sm text-red-500', role: 'alert' }, useLocaleStore().t('加载失败，请刷新重试')),
})
