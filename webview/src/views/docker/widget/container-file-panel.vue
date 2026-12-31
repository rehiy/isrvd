<script lang="ts">
import { Component, Prop, Vue, toNative } from 'vue-facing-decorator'

import { usePortal } from '@/stores'

import api from '@/service/api'

import { ExplorerPanel } from '@/component/explorer'
import { remoteListResult } from '@/component/explorer/helper'
import type { ExplorerAdapter } from '@/component/explorer/types'

// 创建容器文件管理适配器，可用操作由权限决定。
function createFileAdapter(containerId: string): ExplorerAdapter {
    const portal = usePortal()
    const perm = (p: string) => portal.hasPerm(p)
    const can: ExplorerAdapter['can'] = {
        list:       perm('GET /api/docker/container/:id/file/ls'),
        download:   perm('GET /api/docker/container/:id/file/download'),
        upload:     perm('POST /api/docker/container/:id/file/upload'),
        remove:     perm('DELETE /api/docker/container/:id/file/rm'),
        rename:     perm('POST /api/docker/container/:id/file/rename'),
        mkdir:      perm('POST /api/docker/container/:id/file/mkdir'),
        readFile:   perm('GET /api/docker/container/:id/file/read'),
        writeFile:  perm('POST /api/docker/container/:id/file/write'),
        chmod:      perm('POST /api/docker/container/:id/file/chmod'),
        createFile: perm('POST /api/docker/container/:id/file/write'),
        zip:        false,
        unzip:      false,
        preview:    perm('GET /api/docker/container/:id/file/download'),
    }
    return {
        can,
        async list(path: string) {
            const res = await api.dockerContainerFileList(containerId, path)
            return remoteListResult(res.payload)
        },
        async download(path: string, onProgress): Promise<Blob> {
            return await api.dockerContainerFileDownload(containerId, path, onProgress)
        },
        async upload(destDir, file, relativePath, onProgress, signal): Promise<void> {
            const formData = new FormData()
            formData.append('file', file)
            formData.append('path', destDir)
            formData.append('relativePath', relativePath)
            await api.dockerContainerFileUpload(containerId, destDir, formData, onProgress, signal)
        },
        async remove(path, recursive = false): Promise<void> {
            await api.dockerContainerFileDelete(containerId, path, recursive)
        },
        async rename(oldPath, newPath): Promise<void> {
            await api.dockerContainerFileRename(containerId, oldPath, newPath)
        },
        async mkdir(path): Promise<void> {
            await api.dockerContainerFileMkdir(containerId, path)
        },
        async readFile(path): Promise<string> {
            return (await api.dockerContainerFileRead(containerId, path)).payload?.content ?? ''
        },
        async writeFile(path, content): Promise<void> {
            await api.dockerContainerFileWrite(containerId, path, content)
        },
        async chmod(path, mode): Promise<void> {
            await api.dockerContainerFileChmod(containerId, path, mode)
        },
        async createFile(path, content = ''): Promise<void> {
            await api.dockerContainerFileWrite(containerId, path, content, true)
        },
        previewUrl(path, token): string {
            return api.dockerContainerFileURL(containerId, path, token)
        },
    }
}

@Component({ components: { ExplorerPanel } })
class ContainerFilePanel extends Vue {
    @Prop({ required: true }) readonly containerId!: string

    // 当前目标的文件操作适配器
    get adapter(): ExplorerAdapter {
        return createFileAdapter(this.containerId)
    }
}

export default toNative(ContainerFilePanel)
</script>

<template>
  <ExplorerPanel :adapter="adapter" :show-batch-ops="true" :show-mobile-view="true" />
</template>
