<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import type { DockerImageInfo } from '@/service/types'

import { stringColor } from '@/helper/format'

import Combobox from '@/component/combobox.vue'

interface ImageGroup {
    domain: string
    images: DockerImageInfo[]
}

@Component({
    components: { Combobox },
    emits: ['update:modelValue']
})
class ImageSelect extends Vue {
    @Prop({ type: String, default: '' }) readonly modelValue!: string
    @Prop({ type: Array, default: () => [] }) readonly images!: DockerImageInfo[]
    @Prop({ type: String, default: '选择或输入镜像名称' }) readonly placeholder!: string
    @Prop({ type: Boolean, default: false }) readonly disabled!: boolean
    @Prop({ type: Boolean, default: false }) readonly required!: boolean

    domainColor = stringColor

    // 从镜像名称中取仓库域名
    domainOf(repoTag: string) {
        if (!repoTag) {
            return this.$t('本地镜像')
        }
        const parts = repoTag.split('/')
        if (parts.length >= 3) {
            return parts[0]
        }
        if (parts.length === 2 && parts[0].includes('.')) {
            return parts[0]
        }
        return 'docker.io'
    }

    // 返回镜像仓库域名对应的图标。
    domainIcon(domain: string) {
        if (domain === 'docker.io') {
            return 'fa-docker fab'
        }
        if (domain.includes('aliyuncs.com')) {
            return 'fa-cloud fas'
        }
        if (domain.includes('tencentyun.com')) {
            return 'fa-cloud fas'
        }
        if (domain === 'ghcr.io') {
            return 'fa-github fab'
        }
        if (domain === 'gcr.io') {
            return 'fa-google fab'
        }
        if (domain === 'quay.io') {
            return 'fa-ship fas'
        }
        if (domain === '本地镜像') {
            return 'fa-home fas'
        }
        return 'fa-server fas'
    }

    // 返回镜像仓库域名的显示名称，未知域名原样返回。
    domainLabel(domain: string) {
        if (domain === 'docker.io') {
            return 'Docker Hub'
        }
        if (domain.includes('aliyuncs.com')) {
            return this.$t('阿里云')
        }
        if (domain.includes('tencentyun.com')) {
            return this.$t('腾讯云')
        }
        if (domain === 'ghcr.io') {
            return 'GitHub'
        }
        if (domain === 'gcr.io') {
            return 'Google'
        }
        if (domain === 'quay.io') {
            return 'Quay'
        }
        return domain
    }

    // 格式化镜像大小
    formatSize(bytes: number) {
        if (!bytes) {
            return ''
        }
        if (bytes < 1024 * 1024) {
            return (bytes / 1024).toFixed(1) + ' KB'
        }
        if (bytes < 1024 * 1024 * 1024) {
            return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
        }
        return (bytes / (1024 * 1024 * 1024)).toFixed(1) + ' GB'
    }

    // 按标签搜索镜像
    matchingImages(query: string) {
        return query ? this.images.filter(img => img.repoTags?.some(t => t.toLowerCase().includes(query))) : this.images
    }

    // 按仓库域名分组匹配的镜像，Docker Hub 排在最前。
    groupedBy(query: string): ImageGroup[] {
        const groups: Record<string, ImageGroup> = Object.create(null)
        for (const img of this.matchingImages(query)) {
            const domain = this.domainOf(img.repoTags?.[0] || '')
            ;(groups[domain] ||= { domain, images: [] }).images.push(img)
        }
        return Object.values(groups).sort((a, b) => {
            if (a.domain === 'docker.io') {
                return -1
            }
            if (b.domain === 'docker.io') {
                return 1
            }
            if (a.domain === '本地镜像') {
                return 1
            }
            if (b.domain === '本地镜像') {
                return -1
            }
            return a.domain.localeCompare(b.domain)
        })
    }

    // 镜像的首个有效标签，没有时不可选
    selectableTag(image: DockerImageInfo) {
        const tag = image.repoTags?.[0]
        return tag && tag !== '<none>:<none>' ? tag : null
    }
}

export default toNative(ImageSelect)
</script>

<template>
  <Combobox :model-value="modelValue" :placeholder="$t(placeholder)" :disabled="disabled" :required="required" max-height="360px" @update:model-value="$emit('update:modelValue', $event)">
    <template #hint-extra="{ query }">
      <span class="text-xs text-slate-400">{{ matchingImages(query.toLowerCase()).length }} {{ $t('个匹配') }}</span>
    </template>

    <template #default="{ query, select, isSelected, optionAttrs }">
      <div v-for="group in groupedBy(query)" :key="group.domain" class="select-group" :style="{ '--select-group-color': domainColor(group.domain) }">
        <div class="select-search-header">
          <i class="text-xs select-group-icon" :class="domainIcon(group.domain)"></i>
          <span class="text-xs font-semibold text-slate-600">{{ domainLabel(group.domain) }}</span>
          <span class="text-xs text-slate-400">{{ group.images.length }}</span>
        </div>
        <div class="select-list">
          <button
            v-for="img in group.images" :key="img.id + '-' + (img.repoTags?.[0] ?? '')" type="button"
            v-bind="optionAttrs(selectableTag(img), group.domain + ':' + img.id + ':' + (img.repoTags?.[0] || ''))"
            class="select-item select-item-primary"
            :disabled="disabled || !selectableTag(img)"
            @click="selectableTag(img) && select(img.repoTags[0])"
          >
            <div class="row-icon select-item-icon">
              <i class="text-xs" :class="domainIcon(group.domain)"></i>
            </div>
            <div class="flex-1 min-w-0">
              <div class="text-sm font-medium text-slate-700 truncate">{{ img.repoTags?.[0] || img.shortId }}</div>
              <div class="text-xs text-slate-400">{{ img.shortId }} · {{ formatSize(img.size) }}</div>
            </div>
            <i v-if="isSelected(selectableTag(img))" class="fas fa-check text-primary-500 text-xs" aria-hidden="true"></i>
          </button>
        </div>
      </div>
    </template>

    <template #empty="{ query }">
      <div v-if="matchingImages(query.toLowerCase()).length === 0" class="select-empty">
        <i class="fas fa-search select-empty-icon"></i>
        <p class="empty-state-description">{{ images.length === 0 ? $t('无可用镜像') : $t('无匹配镜像') }}</p>
      </div>
    </template>

    <template #footer>
      <div v-if="images.length > 0" class="select-footer">
        <span class="text-xs text-slate-400">{{ $t('共') }} <strong class="text-slate-700">{{ images.length }}</strong> {{ $t('个镜像') }}</span>
      </div>
    </template>
  </Combobox>
</template>
