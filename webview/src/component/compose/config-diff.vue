<script lang="ts">
import { structuredPatch } from 'diff'
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

@Component
class ConfigDiff extends Vue {
    @Prop({ type: String, required: true }) readonly filename!: string
    @Prop({ type: String, required: true }) readonly before!: string
    @Prop({ type: String, required: true }) readonly after!: string

    // 计算两份配置的逐行差异；内容过大或差异过多时返回 null，不再渲染明细。
    get diff() {
        if (this.before.length + this.after.length > 512 * 1024) {
            return null
        }
        const patch = structuredPatch(this.filename, this.filename, this.before, this.after, undefined, undefined, { context: 2, timeout: 50 })
        if (!patch || patch.hunks.reduce((total, hunk) => total + hunk.lines.length, 0) > 400) {
            return null
        }

        let added = 0
        let removed = 0
        const hunks = patch.hunks.map(hunk => {
            let oldLine = hunk.oldStart
            let newLine = hunk.newStart
            const rows = hunk.lines.map(line => {
                const mark = line.charAt(0)
                if (mark === '\\') {
                    return { mark, oldLine: null, newLine: null, text: '' }
                }
                added += Number(mark === '+')
                removed += Number(mark === '-')
                return {
                    mark,
                    oldLine: mark === '+' ? null : oldLine++,
                    newLine: mark === '-' ? null : newLine++,
                    text: line.slice(1).replace(/\r$/, '␍'),
                }
            })
            const oldStart = hunk.oldStart - Number(hunk.oldLines === 0)
            const newStart = hunk.newStart - Number(hunk.newLines === 0)
            return { heading: `@@ -${oldStart},${hunk.oldLines} +${newStart},${hunk.newLines} @@`, rows }
        })
        return { hunks, added, removed }
    }
}

export default toNative(ConfigDiff)
</script>

<template>
  <section class="min-w-0 overflow-hidden rounded-lg border border-slate-200">
    <div class="flex flex-wrap items-center justify-between gap-2 bg-slate-50 px-3 py-2">
      <h3 class="flex items-center gap-2 font-mono text-sm font-semibold text-slate-700">
        <i class="fas fa-file-code text-slate-400" aria-hidden="true"></i>{{ filename }}
      </h3>
      <div v-if="diff" class="flex gap-2 font-mono text-xs font-medium tabular-nums">
        <span class="rounded bg-emerald-50 px-2 py-0.5 text-emerald-700" :title="$t('新增 {0} 行', diff.added)">+{{ diff.added }}</span>
        <span class="rounded bg-red-50 px-2 py-0.5 text-red-700" :title="$t('删除 {0} 行', diff.removed)">−{{ diff.removed }}</span>
      </div>
    </div>
    <p v-if="!diff" class="border-t border-slate-200 px-3 py-3 text-sm text-slate-600">{{ $t('改动过多，无法在此显示差异。仍可继续编辑或提交') }}</p>
    <div v-else class="overflow-x-auto border-t border-slate-200" tabindex="0" role="region" :aria-label="filename">
      <table class="w-full border-collapse whitespace-pre font-mono text-xs leading-6 tabular-nums" :aria-label="$t('文件差异')">
        <thead class="sr-only">
          <tr>
            <th scope="col">{{ $t('原行号') }}</th>
            <th scope="col">{{ $t('新行号') }}</th>
            <th scope="col">{{ $t('文件差异') }}</th>
          </tr>
        </thead>
        <tbody v-for="hunk in diff.hunks" :key="hunk.heading">
          <tr><td colspan="3" class="bg-slate-100 px-3 text-slate-600">{{ hunk.heading }}</td></tr>
          <tr v-for="(row, index) in hunk.rows" :key="index" :class="row.mark === '+' ? 'bg-emerald-50 text-emerald-700' : row.mark === '-' ? 'bg-red-50 text-red-700' : 'text-slate-700'">
            <td class="w-px min-w-8 px-2 text-right text-slate-500 select-none">{{ row.oldLine }}</td>
            <td class="w-px min-w-8 border-r border-slate-200 px-2 text-right text-slate-500 select-none">{{ row.newLine }}</td>
            <td v-if="row.mark === '\\'" class="px-3 text-slate-500 italic">{{ $t('文件末尾无换行') }}</td>
            <td v-else class="px-3"><span class="inline-block w-5 font-semibold select-none">{{ row.mark }}</span>{{ row.text }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
