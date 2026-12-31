<script lang="ts">
/**
 * 通用文件管理面板组件
 *
 * Props：
 *   adapter       操作适配器（必填）
 *   initialPath   初始路径，默认 /
 *   stickyToolbar 整页模式：面板占满内容区高度，工具栏固定、列表独立滚动（默认 false）
 *   showSearch    是否显示搜索框（默认 false）
 *   showBatchOps  是否启用多选/批量删除/移动（默认 false）
 *   showMobileView 是否显示移动端卡片视图（默认 false）
 *
 * 用法（适配器由调用方按 ExplorerAdapter 接口构造后传入）：
 *   // 本地文件管理（完整页面）
 *   <ExplorerPanel :adapter="adapter" :sticky-toolbar="true" :show-search="true" :show-batch-ops="true" :show-mobile-view="true" />
 *
 *   // SSH SFTP 侧边栏（嵌入式面板）
 *   <ExplorerPanel :adapter="adapter" :show-batch-ops="true" :show-mobile-view="true" show-search />
 */
import { Component, Prop, Ref, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import { downloadBlob, getFileIcon, isEditableFile, isPreviewableFile } from '@/helper/file'
import { formatFileSize, formatTime, formatUnixTime } from '@/helper/format'

import PageSearch from '@/component/page-search.vue'

import type { ExplorerAdapter, FileInfo } from './types'
import ChmodModal from './widget/chmod-modal.vue'
import CreateModal from './widget/create-modal.vue'
import DeleteModal from './widget/delete-modal.vue'
import MkdirRow from './widget/mkdir-row.vue'
import ModifyModal from './widget/modify-modal.vue'
import PreviewModal from './widget/preview-modal.vue'
import RenameModal from './widget/rename-modal.vue'
import UnzipModal from './widget/unzip-modal.vue'
import UploadZone from './widget/upload-zone.vue'
import Upload from './widget/upload.vue'
import ZipModal from './widget/zip-modal.vue'

import PageState from '@/component/page-state.vue'

@Component({
    expose: ['refresh', 'navigate'],
    emits: ['path-change'],
    components: {
        Upload, ChmodModal, RenameModal, ModifyModal,
        PreviewModal, DeleteModal, CreateModal,
        ZipModal, UnzipModal, MkdirRow, UploadZone, PageSearch,
        PageState
    },
})
class ExplorerPanel extends Vue {
    portal = usePortal()

    @Prop({ required: true }) adapter!: ExplorerAdapter
    @Prop({ default: '/' }) initialPath!: string
    @Prop({ default: false }) stickyToolbar!: boolean
    @Prop({ default: false }) showSearch!: boolean
    @Prop({ default: false }) showBatchOps!: boolean
    @Prop({ default: false }) showMobileView!: boolean

    @Ref readonly uploadRef!: InstanceType<typeof Upload>
    @Ref readonly uploadZoneRef!: InstanceType<typeof UploadZone>
    @Ref readonly chmodModalRef!: InstanceType<typeof ChmodModal>
    @Ref readonly renameModalRef!: InstanceType<typeof RenameModal>
    @Ref readonly modifyModalRef!: InstanceType<typeof ModifyModal>
    @Ref readonly previewModalRef!: InstanceType<typeof PreviewModal>
    @Ref readonly deleteModalRef!: InstanceType<typeof DeleteModal>
    @Ref readonly createModalRef!: InstanceType<typeof CreateModal>
    @Ref readonly zipModalRef!: InstanceType<typeof ZipModal>
    @Ref readonly unzipModalRef!: InstanceType<typeof UnzipModal>

    currentPath = '/'
    files: FileInfo[] = []
    loading = false
    error = ''
    searchText = ''
    selectedPaths: string[] = []
    calculatedDirs = new Set<string>()
    calculatingDirs = new Set<string>()
    downloadingFile = ''
    mkdirMode = false
    mkdirLoading = false
    private loadGeneration = 0
    private requestedPath = ''
    private refreshDebounceTimer: ReturnType<typeof setTimeout> | null = null

    formatFileSize = formatFileSize
    getFileIcon = getFileIcon
    isEditableFile = isEditableFile
    isPreviewableFile = isPreviewableFile

    // 按搜索词过滤后的文件
    get filteredFiles(): FileInfo[] {
        const keyword = this.searchText.trim().toLowerCase()
        if (!keyword) {
            return this.files
        }
        return this.files.filter(f =>
            f.name.toLowerCase().includes(keyword) ||
            f.path.toLowerCase().includes(keyword) ||
            f.mode.toLowerCase().includes(keyword)
        )
    }

    // 当前路径的面包屑
    get pathParts(): { label: string; path: string }[] {
        if (!this.currentPath || this.currentPath === '/') {
            return []
        }
        return this.currentPath.split('/').filter(Boolean).map((part, index, arr) => ({
            label: part,
            path: '/' + arr.slice(0, index + 1).join('/'),
        }))
    }

    // 当前后端支持的操作
    get can() { return this.adapter.can ?? {} }

    // 是否提供批量选择
    get canSelect(): boolean { return !!(this.showBatchOps && (this.can.remove || this.can.rename)) }

    // 已选路径集合，便于快速查找
    private get selectedPathSet() { return new Set(this.selectedPaths) }

    // 当前可见文件是否全部选中
    get allVisibleSelected(): boolean {
        return this.filteredFiles.length > 0 && this.filteredFiles.every(f => this.selectedPathSet.has(f.path))
    }

    // 当前可见文件是否部分选中
    get partiallyVisibleSelected(): boolean {
        return !this.allVisibleSelected && this.filteredFiles.some(f => this.selectedPathSet.has(f.path))
    }

    // 已选中的文件
    get selectedFiles(): FileInfo[] { return this.files.filter(f => this.selectedPathSet.has(f.path)) }

    // 已选中的文件数
    get selectedCount(): number { return this.selectedPaths.length }

    // 格式化修改时间，兼容时间戳与字符串
    formatModTime(modTime: string | number): string {
        return typeof modTime === 'number' ? formatUnixTime(modTime) : formatTime(modTime)
    }

    // 加载目录并按目录优先、名称升序排列，只采用最近一次请求的结果。
    async loadFiles(path?: string) {
        const generation = ++this.loadGeneration
        const target = path ?? this.currentPath
        this.requestedPath = target
        this.loading = true
        this.error = ''
        try {
            const result = await this.adapter.list(target)
            if (generation !== this.loadGeneration) {
                return
            }
            this.currentPath = result.path
            this.calculatedDirs.clear()
            this.files = [
                ...result.files.filter(f => f.isDir).sort((a, b) => a.name.localeCompare(b.name)),
                ...result.files.filter(f => !f.isDir).sort((a, b) => a.name.localeCompare(b.name)),
            ]
            this.$emit('path-change', this.currentPath)
        } catch {
            if (generation === this.loadGeneration) {
                this.error = this.$t('加载失败')
                this.files = []
            }
        } finally {
            if (generation === this.loadGeneration) {
                this.loading = false
                this.requestedPath = ''
            }
        }
    }

    // 清空选择并重新加载当前目录
    refresh() {
        this.clearSelection()
        this.loadFiles()
    }

    // 上传到当前目录或其子目录后合并刷新，期间切换目录则放弃。
    debouncedLoadFiles(destination: string) {
        const visiblePath = this.currentPath
        const path = visiblePath.replace(/\/+$/, '')
        if (destination !== path && !destination.startsWith(path + '/')) {
            return
        }
        const generation = this.loadGeneration
        if (this.refreshDebounceTimer) {
            clearTimeout(this.refreshDebounceTimer)
        }
        this.refreshDebounceTimer = setTimeout(() => {
            this.refreshDebounceTimer = null
            if (generation === this.loadGeneration && this.currentPath === visiblePath && (!this.loading || this.requestedPath === visiblePath)) {
                this.loadFiles()
            }
        }, 300)
    }

    // 进入指定目录
    navigate(path: string) {
        this.cancelMkdir()
        this.clearSelection()
        this.loadFiles(path)
    }
    // 打开文件时使用的路径，符号链接指向目标
    fileOpenPath(file: FileInfo): string { return file.openPath || resolveLinkOpenPath(file) }
    // 以实际打开路径构造文件信息
    openFile(file: FileInfo): FileInfo {
        const openPath = this.fileOpenPath(file)
        return openPath === file.path ? file : { ...file, path: openPath }
    }

    // 判断文件是否已选中
    isSelected(file: FileInfo) { return this.selectedPathSet.has(file.path) }
    // 切换单个文件的选中状态
    toggleFileSelection(file: FileInfo) {
        this.selectedPaths = this.isSelected(file)
            ? this.selectedPaths.filter(p => p !== file.path)
            : [...this.selectedPaths, file.path]
    }
    // 全选或取消全选当前可见文件
    toggleAllVisible() {
        const paths = new Set(this.filteredFiles.map(f => f.path))
        this.selectedPaths = this.allVisibleSelected
            ? this.selectedPaths.filter(p => !paths.has(p))
            : Array.from(new Set([...this.selectedPaths, ...paths]))
    }
    // 清空选择
    clearSelection() { this.selectedPaths = [] }

    // 按需计算目录大小，同一目录不重复发起。
    async calcDirSize(file: FileInfo) {
        const openPath = this.fileOpenPath(file)
        if (!file.isDir || !this.adapter.dirSize || this.calculatingDirs.has(openPath)) {
            return
        }
        this.calculatingDirs.add(openPath)
        try {
            const size = await this.adapter.dirSize(openPath)
            if (size !== null && this.files.includes(file)) {
                file.size = size
                this.calculatedDirs.add(openPath)
            }
        } finally {
            this.calculatingDirs.delete(openPath)
        }
    }

    // 下载文件，同一时间只处理一个
    async download(file: FileInfo) {
        if (this.downloadingFile) {
            return
        }
        this.downloadingFile = file.name
        try {
            downloadBlob(await this.adapter.download(this.fileOpenPath(file)), file.name)
        } finally {
            this.downloadingFile = ''
        }
    }

    // 打开批量删除弹窗
    startBatchDelete() {
        if (this.selectedCount > 0) {
            this.deleteModalRef?.show(this.adapter, this.selectedFiles)
        }
    }

    // 显示新建目录输入行
    startMkdir() { this.mkdirMode = true }
    // 收起新建目录输入行，提交中不可取消
    cancelMkdir() {
        if (!this.mkdirLoading) {
            this.mkdirMode = false
        }
    }
    // 在当前目录下新建文件夹。
    async confirmMkdir(name: string) {
        const dirName = name.trim()
        if (this.mkdirLoading || !dirName) {
            return
        }
        this.mkdirLoading = true
        try {
            await this.adapter.mkdir(this.currentPath.replace(/\/+$/, '') + '/' + dirName)
            this.portal.showNotification('success', this.$t('创建成功'))
            this.mkdirMode = false
            this.loadFiles()
        } finally {
            this.mkdirLoading = false
        }
    }

    // 打开批量移动弹窗
    startBatchMove() {
        if (this.selectedCount > 0) {
            this.renameModalRef?.show(this.adapter, this.selectedFiles)
        }
    }
    // 打开新建文件弹窗
    startCreate() { this.createModalRef?.show(this.adapter, this.currentPath) }

    mounted() {
        this.currentPath = this.initialPath || '/'
        this.loadFiles()
    }

    unmounted() {
        this.loadGeneration++
        if (this.refreshDebounceTimer) {
            clearTimeout(this.refreshDebounceTimer)
        }
    }
}

// 解析符号链接的目标路径
function resolveLinkOpenPath(file: FileInfo): string {
    if (!file.isLink || !file.linkTarget) {
        return file.path
    }
    if (file.linkTarget.startsWith('/')) {
        return normalizeExplorerPath(file.linkTarget)
    }
    const parent = file.path.replace(/\/[^/]*$/, '') || '/'
    return normalizeExplorerPath(`${parent}/${file.linkTarget}`)
}

// 规范化路径，消除空段、. 和 ..。
function normalizeExplorerPath(path: string): string {
    const absolute = path.startsWith('/')
    const parts: string[] = []
    for (const part of path.split('/')) {
        if (!part || part === '.') {
            continue
        }
        if (part === '..') {
            parts.pop()
            continue
        }
        parts.push(part)
    }
    return `${absolute ? '/' : ''}${parts.join('/')}` || '/'
}

export default toNative(ExplorerPanel)
</script>

<template>
  <!-- 无渲染：提供拖拽事件绑定和 dragOver 状态 -->
  <UploadZone ref="uploadZoneRef" :enabled="!!can.upload" :upload-ref="uploadRef" />

  <div
    :class="['relative flex min-h-0 flex-col', stickyToolbar ? 'h-[calc(100dvh-4rem)] overflow-hidden' : 'h-full']"
    v-bind="uploadZoneRef?.dragAttrs"
  >
    <!-- 拖拽遮罩 -->
    <div
      v-if="uploadZoneRef?.dragOver && can.upload"
      class="absolute inset-0 z-20 flex flex-col items-center justify-center gap-2 border-2 border-dashed rounded pointer-events-none bg-primary-50/90 border-primary-400"
    >
      <i class="fas fa-cloud-arrow-up text-2xl text-primary-500"></i>
      <span class="text-sm font-medium text-primary-600">{{ $t('松手上传到当前目录') }}</span>
      <span class="text-xs text-primary-400">{{ $t('支持文件夹') }}</span>
    </div>

    <!-- ─── 工具栏 ──────────────────────────────────────────────────────────── -->
    <!-- 面板自身固定高度、内容区独立滚动，工具栏无需吸顶（sticky top-16 会在面板内再下移 4rem） -->
    <div class="page-toolbar page-toolbar-static">
      <div class="flex items-center justify-between gap-3">
        <!-- 面包屑导航 -->
        <nav aria-label="breadcrumb" class="flex-1 min-w-0">
          <ol class="flex items-center space-x-2 text-sm overflow-x-auto">
            <li class="flex-shrink-0">
              <button type="button" class="breadcrumb-btn" :aria-label="$t('根目录')" @click="navigate('/')">
                <i class="fas fa-home text-base"></i>
              </button>
            </li>
            <template v-for="(part, index) in pathParts" :key="index">
              <li class="text-slate-300 flex-shrink-0"><i class="fas fa-chevron-right text-xs"></i></li>
              <li v-if="index < pathParts.length - 1" class="flex-shrink-0">
                <button type="button" class="breadcrumb-btn" @click="navigate(part.path)">{{ $t(part.label) }}</button>
              </li>
              <li v-else class="px-3 py-1.5 text-primary-600 font-semibold flex-shrink-0">{{ $t(part.label) }}</li>
            </template>
          </ol>
        </nav>

        <!-- 桌面端搜索框 -->
        <div v-if="showSearch" class="hidden md:block">
          <PageSearch v-model="searchText" search-key="file-explorer" :placeholder="$t('搜索文件...')" type-to-search />
        </div>

        <!-- 桌面端操作按钮 -->
        <div class="action-group hidden md:flex">
          <button v-if="can.list" class="btn btn-secondary" @click="refresh()">
            <i class="fas fa-rotate"></i><span>{{ $t('刷新') }}</span>
          </button>
          <template v-if="selectedCount === 0">
            <button v-if="can.mkdir" class="btn btn-secondary" @click="startMkdir()">
              <i class="fas fa-folder-plus"></i><span>{{ $t('新建目录') }}</span>
            </button>
            <button v-if="can.createFile" class="btn btn-secondary" @click="startCreate()">
              <i class="fas fa-file-circle-plus"></i><span>{{ $t('新建文件') }}</span>
            </button>
            <button v-if="can.upload" class="btn btn-teal" @click="uploadRef?.triggerFileSelect()">
              <i class="fas fa-upload"></i><span>{{ $t('上传文件') }}</span>
            </button>
          </template>
          <template v-if="showBatchOps && selectedCount > 0">
            <button v-if="can.rename" class="btn btn-blue" @click="startBatchMove()">
              <i class="fas fa-file-export" aria-hidden="true"></i><span>{{ $t('移动') }} {{ selectedCount }} {{ $t('项') }}</span>
            </button>
            <button v-if="can.remove" class="btn btn-danger" @click="startBatchDelete()">
              <i class="fas fa-trash"></i><span>{{ $t('删除') }} {{ selectedCount }} {{ $t('项') }}</span>
            </button>
          </template>
        </div>

        <!-- 移动端图标按钮 -->
        <div class="action-group-sm md:hidden">
          <button v-if="can.list" class="btn btn-secondary btn-square" :title="$t('刷新')" @click="refresh()">
            <i class="fas fa-rotate text-sm"></i>
          </button>
          <template v-if="selectedCount === 0">
            <button v-if="can.mkdir" class="btn btn-secondary btn-square" :title="$t('新建目录')" @click="startMkdir()">
              <i class="fas fa-folder-plus text-sm"></i>
            </button>
            <button v-if="can.createFile" class="btn btn-secondary btn-square" :title="$t('新建文件')" @click="startCreate()">
              <i class="fas fa-file-circle-plus text-sm"></i>
            </button>
            <button v-if="can.upload" class="btn btn-teal btn-square" :title="$t('上传文件')" @click="uploadRef?.triggerFileSelect()">
              <i class="fas fa-upload text-sm"></i>
            </button>
          </template>
          <template v-if="showBatchOps && selectedCount > 0">
            <button v-if="can.rename" class="btn btn-blue btn-square" :title="$t('移动 {0} 项', selectedCount)" @click="startBatchMove()">
              <i class="fas fa-file-export text-sm" aria-hidden="true"></i>
            </button>
            <button v-if="can.remove" class="btn btn-danger btn-square" :title="$t('删除 {0} 项', selectedCount)" @click="startBatchDelete()">
              <i class="fas fa-trash text-sm"></i>
            </button>
          </template>
        </div>
      </div>
    </div>

    <!-- 移动端搜索框 -->
    <div v-if="showSearch" class="mobile-search">
      <PageSearch v-model="searchText" search-key="file-explorer" :placeholder="$t('搜索文件...')" width-class="w-full" />
    </div>

    <!-- ─── 上传进度 ────────────────────────────────────────────────────────── -->
    <Upload
      v-if="can.upload"
      ref="uploadRef"
      :adapter="adapter"
      :current-path="currentPath"
      @done="debouncedLoadFiles(currentPath)"
      @refresh="debouncedLoadFiles"
    />

    <!-- ─── 内容区 ──────────────────────────────────────────────────────────── -->
    <div class="flex-1 overflow-y-auto min-h-0">
      <MkdirRow v-if="mkdirMode" :loading="mkdirLoading" @confirm="confirmMkdir" @cancel="cancelMkdir" />
      <!-- ─── 加载中 ──────────────────────────────────────────────────────────── -->
      <PageState v-if="loading" loading />

      <!-- ─── 错误 ────────────────────────────────────────────────────────────── -->
      <PageState v-else-if="error" failed :description="$t('请检查网络或权限后刷新重试')" />

      <!-- ─── 空目录 ──────────────────────────────────────────────────────────── -->
      <PageState v-else-if="filteredFiles.length === 0" class="pointer-events-none" icon="fa-folder-open" :title="files.length === 0 ? $t('此目录为空') : $t('未找到匹配文件')" :description="files.length === 0 ? $t('上传文件或创建新目录开始使用') : $t('尝试更换关键词或清空搜索条件')" />

      <!-- ─── 文件列表 ────────────────────────────────────────────────────────── -->
      <template v-else>
        <!-- 桌面端表格 -->
        <div :class="showMobileView ? 'card-table card-table-desktop' : 'card-table'">
          <table class="data-table">
            <thead>
              <tr class="data-table-heading">
                <th v-if="canSelect" class="w-12 th">
                  <label class="check-label" :title="$t('选择全部可见文件')">
                    <input type="checkbox" class="rounded border-slate-300 text-primary-500 focus:ring-primary-500" :aria-label="$t('选择全部可见文件')" :checked="allVisibleSelected" :indeterminate="partiallyVisibleSelected" @change="toggleAllVisible()" />
                  </label>
                </th>
                <th class="th">{{ $t('名称') }}</th>
                <th class="w-32 th">{{ $t('大小') }}</th>
                <th class="w-32 th">{{ $t('权限') }}</th>
                <th class="w-32 th">{{ $t('修改时间') }}</th>
                <th class="w-48 th-right">{{ $t('操作') }}</th>
              </tr>
            </thead>
            <tbody class="data-table-body">
              <tr v-for="file in filteredFiles" :key="file.path" class="data-table-row">
                <td v-if="canSelect" class="px-4 py-3 w-12">
                  <label class="check-label" :title="$t('选择 {0}', file.name)">
                    <input type="checkbox" class="rounded border-slate-300 text-primary-500 focus:ring-primary-500" :aria-label="$t('选择 {0}', file.name)" :checked="isSelected(file)" @change="toggleFileSelection(file)" />
                  </label>
                </td>
                <td class="td-resource">
                  <div class="inline-info">
                    <div :class="['row-icon', file.isDir ? 'bg-amber-400' : 'bg-blue-400']">
                      <i :class="getFileIcon(file)" class="text-white text-sm"></i>
                    </div>
                    <div class="min-w-0">
                      <button v-if="file.isDir" type="button" class="item-title hover:text-primary-600 transition-colors text-left" @click="navigate(fileOpenPath(file))">
                        {{ file.name }}
                      </button>
                      <span v-else class="item-title">{{ file.name }}</span>
                      <span v-if="file.isLink && file.linkTarget" class="item-subtitle">{{ file.linkTarget }}</span>
                    </div>
                  </div>
                </td>
                <td class="px-4 py-3">
                  <span v-if="!file.isDir" class="text-sm text-slate-600">{{ formatFileSize(file.size) }}</span>
                  <button v-else-if="adapter.dirSize" type="button" class="btn btn-ghost btn-sm" :title="$t('计算大小')" :disabled="calculatingDirs.has(fileOpenPath(file))" :aria-busy="calculatingDirs.has(fileOpenPath(file))" @click="calcDirSize(file)">
                    <i v-if="calculatingDirs.has(fileOpenPath(file))" class="fas fa-spinner fa-spin" aria-hidden="true"></i>{{ $t('计算大小') }}
                  </button>
                  <span v-if="file.isDir && calculatedDirs.has(fileOpenPath(file))" class="block text-sm text-slate-600">{{ formatFileSize(file.size) }}</span>
                </td>
                <td class="px-4 py-3">
                  <code class="px-2 py-1 bg-slate-100 rounded-lg text-xs text-slate-700 font-mono">{{ file.mode }}</code>
                </td>
                <td class="px-4 py-3">
                  <span class="text-sm text-slate-600 whitespace-nowrap">{{ formatModTime(file.modTime) }}</span>
                </td>
                <td class="px-4 py-3">
                  <div class="table-actions">
                    <template v-if="file.isDir">
                      <button v-if="can.list" class="btn-icon btn-icon-slate" :title="$t('进入目录')" :aria-label="$t('进入目录')" @click="navigate(fileOpenPath(file))">
                        <i class="fas fa-folder-open text-xs"></i>
                      </button>
                      <button v-if="can.zip" class="btn-icon btn-icon-amber" :title="$t('压缩')" :aria-label="$t('压缩')" @click="zipModalRef?.show(adapter, file)">
                        <i class="fas fa-file-zipper text-xs"></i>
                      </button>
                    </template>
                    <template v-else>
                      <button v-if="can.download" class="btn-icon btn-icon-slate" :title="$t('下载')" :aria-label="$t('下载')" :disabled="!!downloadingFile" :aria-busy="downloadingFile === file.name" @click="download(file)">
                        <i class="fas text-xs" :class="downloadingFile === file.name ? 'fa-spinner fa-spin' : 'fa-download'"></i>
                      </button>
                      <button v-if="can.preview && isPreviewableFile(file.name)" class="btn-icon btn-icon-slate" :title="$t('预览')" :aria-label="$t('预览')" @click="previewModalRef?.show(adapter, openFile(file))">
                        <i class="fas fa-eye text-xs"></i>
                      </button>
                      <button v-if="can.unzip && file.name.endsWith('.zip')" class="btn-icon btn-icon-amber" :title="$t('解压')" :aria-label="$t('解压')" @click="unzipModalRef?.show(adapter, file)">
                        <i class="fas fa-box-open text-xs"></i>
                      </button>
                      <button v-if="can.readFile && can.writeFile && isEditableFile(file.name, file.size, portal.maxEditSize)" class="btn-icon btn-icon-blue" :title="$t('编辑')" :aria-label="$t('编辑')" @click="modifyModalRef?.show(adapter, openFile(file))">
                        <i class="fas fa-pen text-xs"></i>
                      </button>
                    </template>
                    <button v-if="can.rename" class="btn-icon btn-icon-blue" :title="$t('重命名 / 移动')" :aria-label="$t('重命名 / 移动')" @click="renameModalRef?.show(adapter, file)">
                      <i class="fas fa-pen-to-square text-xs" aria-hidden="true"></i>
                    </button>
                    <button v-if="can.chmod" class="btn-icon btn-icon-slate" :title="$t('权限')" :aria-label="$t('权限')" @click="chmodModalRef?.show(adapter, file)">
                      <i class="fas fa-key text-xs"></i>
                    </button>
                    <button v-if="can.remove" class="btn-icon btn-icon-red" :title="$t('删除')" :aria-label="$t('删除')" @click="deleteModalRef?.show(adapter, file)">
                      <i class="fas fa-trash text-xs"></i>
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- 移动端卡片视图 -->
        <div v-if="showMobileView" class="card-list-mobile">
          <div v-for="file in filteredFiles" :key="file.path" class="card-interactive">
            <div class="card-info-row">
              <label v-if="canSelect" class="check-label flex-shrink-0">
                <input type="checkbox" class="rounded border-slate-300 text-primary-500 focus:ring-primary-500" :aria-label="$t('选择 {0}', file.name)" :checked="isSelected(file)" @change="toggleFileSelection(file)" />
              </label>
              <div :class="['list-icon', file.isDir ? 'bg-amber-400' : 'bg-blue-400']">
                <i :class="getFileIcon(file)" class="text-white text-base"></i>
              </div>
              <div class="min-w-0">
                <button v-if="file.isDir" type="button" class="item-title-sm hover:text-primary-600 transition-colors text-left" @click="navigate(fileOpenPath(file))">{{ file.name }}</button>
                <span v-else class="item-title-sm">{{ file.name }}</span>
                <span v-if="file.isLink && file.linkTarget" class="item-subtitle">{{ file.linkTarget }}</span>
                <span v-else-if="!file.isDir" class="item-subtitle">{{ formatFileSize(file.size) }}</span>
              </div>
            </div>
            <div class="card-prop-row">
              <span class="prop-label">{{ $t('修改时间') }}</span>
              <span class="text-xs text-slate-500">{{ formatModTime(file.modTime) }}</span>
            </div>
            <div class="card-prop-row-start">
              <span class="prop-label-start">{{ $t('权限') }}</span>
              <code class="text-xs bg-slate-100 px-2 py-0.5 rounded-lg font-mono text-slate-700">{{ file.mode }}</code>
            </div>
            <div v-if="file.isDir && adapter.dirSize" class="card-prop-row-start">
              <span class="prop-label-start">{{ $t('大小') }}</span>
              <div class="inline-info">
                <button type="button" class="btn btn-ghost btn-sm shrink-0" :title="$t('计算大小')" :disabled="calculatingDirs.has(fileOpenPath(file))" :aria-busy="calculatingDirs.has(fileOpenPath(file))" @click="calcDirSize(file)">
                  <i v-if="calculatingDirs.has(fileOpenPath(file))" class="fas fa-spinner fa-spin" aria-hidden="true"></i>{{ $t('计算大小') }}
                </button>
                <span v-if="calculatedDirs.has(fileOpenPath(file))" class="text-xs text-slate-600">{{ formatFileSize(file.size) }}</span>
              </div>
            </div>
            <div class="card-actions">
              <template v-if="file.isDir">
                <button v-if="can.list" class="btn-icon btn-icon-slate" @click="navigate(fileOpenPath(file))"><i class="fas fa-folder-open text-xs"></i><span class="text-xs ml-1">{{ $t('进入') }}</span></button>
                <button v-if="can.zip" class="btn-icon btn-icon-amber" @click="zipModalRef?.show(adapter, file)"><i class="fas fa-file-zipper text-xs"></i><span class="text-xs ml-1">{{ $t('压缩') }}</span></button>
              </template>
              <template v-else>
                <button v-if="can.download" class="btn-icon btn-icon-slate" :title="$t('下载')" :disabled="!!downloadingFile" :aria-busy="downloadingFile === file.name" @click="download(file)"><i class="fas text-xs" :class="downloadingFile === file.name ? 'fa-spinner fa-spin' : 'fa-download'"></i><span class="text-xs ml-1">{{ $t('下载') }}</span></button>
                <button v-if="can.preview && isPreviewableFile(file.name)" class="btn-icon btn-icon-slate" @click="previewModalRef?.show(adapter, openFile(file))"><i class="fas fa-eye text-xs"></i><span class="text-xs ml-1">{{ $t('预览') }}</span></button>
                <button v-if="can.unzip && file.name.endsWith('.zip')" class="btn-icon btn-icon-amber" @click="unzipModalRef?.show(adapter, file)"><i class="fas fa-box-open text-xs"></i><span class="text-xs ml-1">{{ $t('解压') }}</span></button>
                <button v-if="can.readFile && can.writeFile && isEditableFile(file.name, file.size, portal.maxEditSize)" class="btn-icon btn-icon-blue" @click="modifyModalRef?.show(adapter, openFile(file))"><i class="fas fa-pen text-xs"></i><span class="text-xs ml-1">{{ $t('编辑') }}</span></button>
              </template>
              <button v-if="can.rename" class="btn-icon btn-icon-blue" @click="renameModalRef?.show(adapter, file)"><i class="fas fa-pen-to-square text-xs" aria-hidden="true"></i><span class="text-xs ml-1">{{ $t('重命名 / 移动') }}</span></button>
              <button v-if="can.chmod" class="btn-icon btn-icon-slate" @click="chmodModalRef?.show(adapter, file)"><i class="fas fa-key text-xs"></i><span class="text-xs ml-1">{{ $t('权限') }}</span></button>
              <button v-if="can.remove" class="btn-icon btn-icon-red" @click="deleteModalRef?.show(adapter, file)"><i class="fas fa-trash text-xs"></i><span class="text-xs ml-1">{{ $t('删除') }}</span></button>
            </div>
          </div>
        </div>
      </template>
    </div>

    <!-- ─── 弹窗 ────────────────────────────────────────────────────────────── -->
    <ChmodModal ref="chmodModalRef" @success="refresh()" />
    <RenameModal ref="renameModalRef" @success="refresh()" />
    <ModifyModal ref="modifyModalRef" @success="refresh()" />
    <PreviewModal ref="previewModalRef" />
    <DeleteModal ref="deleteModalRef" @success="refresh()" />
    <CreateModal ref="createModalRef" @success="refresh()" />
    <ZipModal ref="zipModalRef" @success="refresh()" />
    <UnzipModal ref="unzipModalRef" @success="refresh()" />
  </div>
</template>
