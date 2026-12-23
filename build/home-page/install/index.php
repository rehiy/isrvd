<?php
/**
 * iSrvd 安装脚本代理
 *
 * 部署地址：https://isrvd.rehiy.com/install/
 * 功能说明：按安装方式返回本地系统服务或 Docker 安装脚本，文件由部署脚本更新。
 *
 * 请求参数（GET）：
 *   script  安装方式，可选 systemd（默认）或 docker。
 *
 * 响应格式：
 *   Shell 脚本文本；非法参数返回 HTTP 400，本地脚本缺失或无效时返回 HTTP 502。
 *
 * 缓存策略：
 *   成功响应缓存 1 小时；错误响应不缓存。
 *   反向代理/CDN 缓存键须包含 script 查询参数。
 */

// ── 常量配置 ──────────────────────────────────────────────

const CONTENT_TYPE = 'text/plain; charset=utf-8';
const CACHE_TTL    = 3600; // 1 小时
const SCRIPT_FILES = [
    'systemd' => 'isrvd-v4-systemd.sh',
    'docker'  => 'isrvd-v4-docker.sh',
];

// ── 入口 ──────────────────────────────────────────────────

/**
 * 校验安装方式，并返回对应的本地安装脚本内容。
 */
function main(): void
{
    $script = $_GET['script'] ?? 'systemd';
    if (!is_string($script) || !array_key_exists($script, SCRIPT_FILES)) {
        respond("Error: script must be systemd or docker.\n", 400);
    }

    $file    = __DIR__ . '/' . SCRIPT_FILES[$script];
    $content = @file_get_contents($file);
    if ($content === false || !isValidScript($content)) {
        respond("Error: unable to read installer script.\n", 502);
    }

    respond($content);
}

// ── 工具函数 ──────────────────────────────────────────────

/**
 * 输出响应并终止请求。
 * 仅 HTTP 200 响应使用 CACHE_TTL，其余响应禁止缓存。
 */
function respond(string $content, int $status = 200): void
{
    http_response_code($status);
    header('Content-Type: ' . CONTENT_TYPE);
    header('Cache-Control: ' . ($status === 200
        ? 'public, max-age=' . CACHE_TTL
        : 'no-store'));
    header('Content-Length: ' . strlen($content));
    echo $content;
    exit;
}

/**
 * 仅接受本项目安装器使用的 Bash 脚本格式。
 */
function isValidScript(string $content): bool
{
    $header = "#!/bin/bash\nset -euo pipefail\n";
    return strncmp($content, $header, strlen($header)) === 0;
}

main();
