<script lang="ts">
import { useId } from 'vue'
import { Component, Setup, Vue, toNative } from 'vue-facing-decorator'

import { runInBatches } from '@/helper/batch'

import BaseModal from '@/component/modal.vue'

import type { FileInfo, ExplorerAdapter } from '../types'

@Component({
    expose: ['show'],
    emits: ['success'],
    components: { BaseModal },
})
class RenameModal extends Vue {
    @Setup(useId) readonly formId!: string

    isOpen = false
    modalLoading = false
    adapter: ExplorerAdapter | null = null
    files: FileInfo[] = []
    input = ''

    // 去除首尾空格的输入
    get trimmedInput() { return this.input.trim() }

    // 输入是否指定了目标目录
    get inputIsDir() { return this.trimmedInput.endsWith('/') }

    // 校验目标路径；多选只能移动到目录，单选不能与原路径相同。
    get isValidInput() {
        const v = this.trimmedInput
        if (!v || v.includes('\\')) {
            return false
        }
        if (this.files.length > 1 && !this.inputIsDir) {
            return false
        }
        if (this.files.length === 1) {
            const file = this.files[0]
            if (file) {
                const dst = this.toAbs(this.resolveTarget(file), file)
                if (dst && dst === file.path) {
                    return false
                }
            }
        }
        return true
    }

    // 弹窗标题
    get title() {
        return this.files.length > 1
            ? this.$t('重命名 / 移动 {0} 项', this.files.length)
            : this.$t('重命名 / 移动')
    }

    // 各文件移动前后的路径
    get previewTargets(): { src: string; abs: string }[] {
        return this.files.map(f => ({
            src: f.path,
            abs: this.isValidInput ? this.toAbs(this.resolveTarget(f), f) : '',
        }))
    }

    // 计算单个文件的目标路径
    resolveTarget(file: FileInfo): string {
        const t = this.trimmedInput
        // 以 / 结尾 → 移入该目录并保持原名
        return this.inputIsDir ? `${t}${file.name}` : t
    }

    // 将相对/绝对 target 还原为逻辑绝对路径（仅用于预览）
    toAbs(target: string, file: FileInfo): string {
        if (!target) {
            return ''
        }
        if (target.startsWith('/')) {
            return target
        }
        const idx = file.path.lastIndexOf('/')
        const dir = idx < 1 ? '/' : file.path.slice(0, idx)
        return dir === '/' ? `/${target}` : `${dir}/${target}`
    }

    // 打开弹窗，单个文件时填入原名称
    show(adapter: ExplorerAdapter, target: FileInfo | FileInfo[]) {
        this.adapter = adapter
        this.files = Array.isArray(target) ? target : [target]
        this.input = this.files.length === 1 ? (this.files[0]?.name ?? '') : ''
        this.isOpen = true
    }

    // 分批重命名或移动文件
    async handleConfirm() {
        if (this.modalLoading || !this.isValidInput || this.files.length === 0 || !this.adapter) {
            return
        }
        this.modalLoading = true
        try {
            const adapter = this.adapter
            await runInBatches(this.files, 5, f => adapter.rename(f.path, this.toAbs(this.resolveTarget(f), f)))
            this.isOpen = false
            this.$emit('success')
        } finally {
            this.modalLoading = false
        }
    }
}

export default toNative(RenameModal)
</script>

<template>
  <BaseModal v-model="isOpen" :title="title" :loading="modalLoading" :confirm-disabled="!isValidInput" :confirm-form="formId">
    <form :id="formId" class="space-y-4" @submit.prevent="handleConfirm">
      <div>
        <label for="fmRenameInput" class="form-label">{{ $t('目标路径') }}</label>
        <div class="relative">
          <div class="absolute inset-y-0 left-0 pl-3 flex items-center pointer-events-none">
            <i :class="inputIsDir ? 'fas fa-folder text-blue-400' : 'fas fa-file-export text-slate-400'"></i>
          </div>
          <input
            id="fmRenameInput"
            v-model="input"
            type="text"
            :disabled="modalLoading"
            autofocus
            class="input pl-9"
            :placeholder="$t('请输入目标路径')"
          >
        </div>
        <p class="form-help">
          {{ $t('以') }} <code class="bg-slate-100 px-1 rounded">/</code> {{ $t('结尾 → 移入该目录并保持原名；否则 → 完整目标路径（仅单文件）') }}
          {{ $t('例如：') }}<code>{{ files.length > 1 ? '/backup/' : 'new.txt, /backup/new.txt, /backup/' }}</code>
        </p>
      </div>

      <div>
        <p class="text-xs font-medium text-slate-500 mb-1.5">{{ $t('操作预览（共') }} {{ files.length }} {{ $t('项）') }}</p>
        <div class="panel-frame">
          <div class="grid grid-cols-[1fr_auto_1fr] bg-slate-100 border-b border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-500">
            <span>{{ $t('原路径') }}</span><span></span><span>{{ $t('目标路径') }}</span>
          </div>
          <div class="max-h-52 overflow-auto divide-y divide-slate-100">
            <div
              v-for="item in previewTargets"
              :key="item.src"
              class="grid grid-cols-[1fr_auto_1fr] items-center gap-2 px-3 py-2 text-xs hover:bg-slate-50"
            >
              <span class="font-mono truncate text-slate-600" :title="item.src">{{ item.src }}</span>
              <i class="fas fa-arrow-right text-slate-300 shrink-0"></i>
              <span
                class="font-mono truncate"
                :class="item.abs ? 'text-blue-600' : 'text-slate-300 italic'"
                :title="item.abs"
              >{{ item.abs || $t('请输入目标路径') }}</span>
            </div>
          </div>
        </div>
      </div>
    </form>
    <template #confirm-text>{{ $t('重命名 / 移动') }}</template>
  </BaseModal>
</template>
