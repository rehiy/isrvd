<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { ExplorerPanel } from '@/component/explorer'
import { remoteListResult } from '@/component/explorer/helper'
import type { ExplorerAdapter } from '@/component/explorer/types'

// 创建 SFTP 文件管理适配器，可用操作由权限决定。
function createSftpAdapter(hostId: string): ExplorerAdapter {
    const portal = usePortal()
    const perm = (p: string) => portal.hasPerm(p)
    const can: ExplorerAdapter['can'] = {
        list: perm('GET /api/remote/sftp/:id/ls'),
        download: perm('GET /api/remote/sftp/:id/download'),
        upload: perm('POST /api/remote/sftp/:id/upload'),
        remove: perm('DELETE /api/remote/sftp/:id/rm'),
        rename: perm('POST /api/remote/sftp/:id/rename'),
        mkdir: perm('POST /api/remote/sftp/:id/mkdir'),
        readFile: perm('GET /api/remote/sftp/:id/read'),
        writeFile: perm('POST /api/remote/sftp/:id/write'),
        chmod: perm('POST /api/remote/sftp/:id/chmod'),
        preview: perm('GET /api/remote/sftp/:id/download'),
        createFile: perm('POST /api/remote/sftp/:id/write'),
        zip: false,
        unzip: false,
    }
    return {
        can,
        async list(path: string) {
            const res = await api.remoteSftpList(hostId, path)
            return remoteListResult(res.payload)
        },
        async download(path, onProgress): Promise<Blob> {
            return await api.remoteSftpDownload(hostId, path, onProgress)
        },
        async upload(destDir, file, relativePath, onProgress, signal): Promise<void> {
            const formData = new FormData()
            formData.append('file', file)
            formData.append('path', destDir)
            formData.append('relativePath', relativePath)
            await api.remoteSftpUpload(hostId, destDir, formData, onProgress, signal)
        },
        async remove(path, recursive = false): Promise<void> { await api.remoteSftpDelete(hostId, path, recursive) },
        async rename(oldPath, newPath): Promise<void> { await api.remoteSftpRename(hostId, { oldPath, newPath }) },
        async mkdir(path): Promise<void> { await api.remoteSftpMkdir(hostId, { path }) },
        async readFile(path): Promise<string> { return (await api.remoteSftpRead(hostId, path)).payload?.content ?? '' },
        async writeFile(path, content): Promise<void> { await api.remoteSftpWrite(hostId, { path, content }) },
        async chmod(path, mode): Promise<void> { await api.remoteSftpFileChmod(hostId, { path, mode }) },
        async dirSize(path): Promise<number | null> { return (await api.remoteSftpDirSize(hostId, path)).payload?.size ?? null },
        previewUrl(path, token): string { return api.remoteSftpDownloadURL(hostId, path, token) },
        async createFile(path, content = ''): Promise<void> { await api.remoteSftpWrite(hostId, { path, content }, true) },
    }
}

@Component({ components: { ExplorerPanel } })
class SftpPanel extends Vue {
    @Prop({ required: true }) readonly hostId!: string

    // 当前目标的文件操作适配器
    get adapter(): ExplorerAdapter {
        return createSftpAdapter(this.hostId)
    }
}

export default toNative(SftpPanel)
</script>

<template>
  <ExplorerPanel :adapter="adapter" :show-batch-ops="true" :show-mobile-view="true" show-search />
</template>
