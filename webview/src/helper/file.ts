// 不支持在线编辑的文件扩展名
const BINARY_EXTENSIONS = new Set([
    // 图片 / 音视频 / 字体
    'jpg', 'jpeg', 'png', 'gif', 'bmp', 'webp', 'ico', 'icns', 'tif', 'tiff', 'psd', 'heic', 'avif',
    'mp3', 'wav', 'ogg', 'm4a', 'flac', 'aac', 'wma', 'mid', 'midi',
    'mp4', 'webm', 'avi', 'mov', 'm4v', 'mkv', 'flv', 'wmv', 'mpg', 'mpeg',
    'ttf', 'otf', 'woff', 'woff2', 'eot',
    // 压缩包 / 镜像 / 安装包
    'zip', 'rar', '7z', 'tar', 'gz', 'tgz', 'bz2', 'tbz2', 'xz', 'txz', 'zst', 'lz', 'lz4', 'z', 'cab',
    'iso', 'img', 'dmg', 'deb', 'rpm', 'apk', 'ipa', 'jar', 'war', 'ear', 'whl', 'egg', 'gem', 'nupkg',
    // 可执行 / 库 / 编译产物
    'exe', 'dll', 'so', 'dylib', 'bin', 'o', 'a', 'obj', 'lib', 'class', 'pyc', 'pyo', 'wasm', 'node',
    // 文档 / 数据库 / 其他二进制
    'pdf', 'doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx', 'odt', 'ods', 'odp', 'epub',
    'db', 'sqlite', 'sqlite3', 'mdb', 'dat', 'pack', 'idx', 'parquet', 'der', 'p12', 'pfx', 'jks', 'keystore'
])

export type PreviewFileType = 'image' | 'audio' | 'video' | 'pdf' | ''

// 可预览文件的 MIME 类型
const PREVIEW_MIME_MAP: Record<string, string> = {
    jpg: 'image/jpeg',
    jpeg: 'image/jpeg',
    png: 'image/png',
    gif: 'image/gif',
    bmp: 'image/bmp',
    svg: 'image/svg+xml',
    webp: 'image/webp',
    ico: 'image/x-icon',
    tiff: 'image/tiff',
    tif: 'image/tiff',
    mp3: 'audio/mpeg',
    wav: 'audio/wav',
    ogg: 'audio/ogg',
    m4a: 'audio/mp4',
    flac: 'audio/flac',
    aac: 'audio/aac',
    mp4: 'video/mp4',
    webm: 'video/webm',
    mov: 'video/quicktime',
    m4v: 'video/x-m4v',
    mkv: 'video/x-matroska',
    pdf: 'application/pdf'
}

// 文件扩展名对应的图标
const FILE_ICON_MAP: Record<string, string> = {
    'txt': 'fas fa-file-alt',
    'md': 'fab fa-markdown',
    'pdf': 'fas fa-file-pdf',
    'doc': 'fas fa-file-word',
    'docx': 'fas fa-file-word',
    'xls': 'fas fa-file-excel',
    'xlsx': 'fas fa-file-excel',
    'ppt': 'fas fa-file-powerpoint',
    'pptx': 'fas fa-file-powerpoint',
    'zip': 'fas fa-file-archive',
    'rar': 'fas fa-file-archive',
    '7z': 'fas fa-file-archive',
    'tar': 'fas fa-file-archive',
    'gz': 'fas fa-file-archive',
    'jpg': 'fas fa-file-image',
    'jpeg': 'fas fa-file-image',
    'png': 'fas fa-file-image',
    'gif': 'fas fa-file-image',
    'bmp': 'fas fa-file-image',
    'svg': 'fas fa-file-image',
    'mp3': 'fas fa-file-audio',
    'wav': 'fas fa-file-audio',
    'ogg': 'fas fa-file-audio',
    'm4a': 'fas fa-file-audio',
    'flac': 'fas fa-file-audio',
    'aac': 'fas fa-file-audio',
    'mp4': 'fas fa-file-video',
    'webm': 'fas fa-file-video',
    'avi': 'fas fa-file-video',
    'mov': 'fas fa-file-video',
    'm4v': 'fas fa-file-video',
    'mkv': 'fas fa-file-video',
    'js': 'fab fa-js-square',
    'html': 'fab fa-html5',
    'css': 'fab fa-css3-alt',
    'php': 'fab fa-php',
    'py': 'fab fa-python',
    'java': 'fab fa-java',
    'cpp': 'fas fa-file-code',
    'c': 'fas fa-file-code',
    'go': 'fas fa-file-code',
    'sql': 'fas fa-database'
}

// 备份文件后缀，判断类型时忽略
const BACKUP_SUFFIXES = ['bak', 'orig', 'old', 'backup', 'tmp', 'swp']

// 返回小写的文件扩展名，没有扩展名时为空。
const fileExtension = (filename: string): string => {
    const idx = filename.lastIndexOf('.')
    return idx < 0 ? '' : filename.slice(idx + 1).toLowerCase()
}

// 忽略备份后缀后的真实扩展名；无扩展名返回空串
const effectiveExtension = (filename: string): string => {
    let name = filename.toLowerCase()
    while (BACKUP_SUFFIXES.includes(fileExtension(name)) && name.lastIndexOf('.') > 0) {
        name = name.slice(0, name.lastIndexOf('.'))
    }
    const idx = name.lastIndexOf('.')
    return idx <= 0 ? '' : name.slice(idx + 1)
}

/**
 * 是否允许在线编辑：采用「排除已知二进制扩展名 + 大小限制」策略，
 * 无扩展名或未知扩展名的文件默认允许，真正的二进制内容由后端读取时嗅探拒绝。
 */
export const isEditableFile = (filename: string, size?: number, maxSize?: number): boolean => {
    if (!filename) {
        return false
    }
    if (typeof size === 'number' && typeof maxSize === 'number' && size > maxSize) {
        return false
    }
    return !BINARY_EXTENSIONS.has(effectiveExtension(filename))
}

// 返回文件的预览类型，不支持预览时为空。
export const getPreviewType = (filename: string): PreviewFileType => {
    if (!filename) {
        return ''
    }
    const mime = PREVIEW_MIME_MAP[fileExtension(filename)]
    if (!mime) {
        return ''
    }
    if (mime === 'application/pdf') {
        return 'pdf'
    }
    const type = mime.split('/')[0]
    return type === 'image' || type === 'audio' || type === 'video' ? type : ''
}

// 判断文件是否可预览
export const isPreviewableFile = (filename: string): boolean => getPreviewType(filename) !== ''

// 返回预览使用的 MIME 类型，未知类型按二进制处理。
export const getPreviewMimeType = (filename: string): string => {
    return PREVIEW_MIME_MAP[fileExtension(filename)] || 'application/octet-stream'
}

// 返回文件或目录的图标类名。
export const getFileIcon = (file: { isDir: boolean; name: string }): string => {
    if (file.isDir) {
        return 'fas fa-folder'
    }
    return FILE_ICON_MAP[fileExtension(file.name)] || 'fas fa-file'
}

/**
 * 用 Blob 触发浏览器下载，下载完成后自动释放 ObjectURL
 */
export const downloadBlob = (blob: Blob, filename: string): void => {
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 10000)
}
