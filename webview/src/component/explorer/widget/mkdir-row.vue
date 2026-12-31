<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

@Component({
    emits: ['confirm', 'cancel'],
})
class MkdirRow extends Vue {
    @Prop({ type: Boolean, default: false }) readonly loading!: boolean

    name = ''

    // 提交目录名，空名称不提交
    handleConfirm() {
        const trimmed = this.name.trim()
        if (this.loading || !trimmed) {
            return
        }
        this.$emit('confirm', trimmed)
    }

    // 取消新建，提交中不可取消
    handleCancel() {
        if (!this.loading) {
            this.$emit('cancel')
        }
    }
}

export default toNative(MkdirRow)
</script>

<template>
  <form class="card-body flex flex-wrap items-center gap-2" @submit.prevent="handleConfirm" @keydown.esc.prevent="handleCancel">
    <div class="row-icon bg-amber-400 flex-shrink-0">
      <i class="fas fa-folder text-white text-sm" aria-hidden="true"></i>
    </div>
    <input
      v-model="name"
      class="input text-sm py-1 flex-1 min-w-0"
      :aria-label="$t('请输入目录名称')"
      :placeholder="$t('请输入目录名称')"
      :disabled="loading"
      autofocus
    >
    <button type="submit" class="btn btn-primary" :disabled="loading || !name.trim()" :aria-busy="loading">
      <i :class="loading ? 'fas fa-spinner fa-spin' : 'fas fa-folder-plus'" aria-hidden="true"></i><span>{{ $t('新建') }}</span>
    </button>
    <button type="button" class="btn btn-secondary" :disabled="loading" @click="handleCancel">
      <i class="fas fa-xmark" aria-hidden="true"></i><span>{{ $t('取消') }}</span>
    </button>
  </form>
</template>
