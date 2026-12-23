#!/bin/sh
# 完整更新服务器上的 iSrvd 首页目录（BusyBox sh + wget）
#
# 用法：
#   sh home-update.sh [目标目录]
#
# 默认目标目录：/var/www/default/com.rehiy.isrvd
# 可选环境变量：BASE_URL、SCRIPTS_BASE_URL、RELEASES_API_URL、TIMEOUT（wget 超时秒数）
#
# 说明：
#   - 同步首页目录的全部文件，PHP 入口只读取本地文件，不再自行下载。
#   - 先全部下载并校验到临时目录，全部通过后再逐个原子替换，避免半更新。

set -eu

TARGET="${1:-/var/www/default/com.rehiy.isrvd}"
BASE_URL="${BASE_URL:-https://raw.githubusercontent.com/rehiy/isrvd/refs/heads/master/build/home-page}"
SCRIPTS_BASE_URL="${SCRIPTS_BASE_URL:-https://raw.githubusercontent.com/rehiy/isrvd/refs/heads/master/scripts}"
RELEASES_API_URL="${RELEASES_API_URL:-https://api.github.com/repos/rehiy/isrvd/releases/latest}"
TIMEOUT="${TIMEOUT:-15}"

# 本地相对路径|上游 URL
SYNC_FILES="
index.html|$BASE_URL/index.html
logo.svg|$BASE_URL/logo.svg
install/index.php|$BASE_URL/install/index.php
install/isrvd-v4-systemd.sh|$SCRIPTS_BASE_URL/isrvd-system.sh
install/isrvd-v4-docker.sh|$SCRIPTS_BASE_URL/isrvd-docker.sh
update/index.php|$BASE_URL/update/index.php
update/latest.json|$RELEASES_API_URL
"

[ -d "$TARGET" ] || {
    echo "目标目录不存在: $TARGET" >&2
    exit 1
}

command -v wget >/dev/null 2>&1 || {
    echo "未找到 wget" >&2
    exit 1
}

tmp="$TARGET/.home-page-update.$$"
mkdir "$tmp" || {
    echo "无法创建临时目录: $tmp" >&2
    exit 1
}
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

die() {
    echo "更新失败: $1" >&2
    exit 1
}

download() {
    dl_src=$1
    dl_dst=$2
    wget -q -T "$TIMEOUT" -O "$dl_dst" "$dl_src" || die "下载失败 $dl_src"
    [ -s "$dl_dst" ] || die "内容为空 $dl_src"
}

validate() {
    val_name=$1
    val_file=$2
    case "$val_name" in
        *.php)
            # 防止把上游 404/错误页写成 PHP 入口
            head -c 5 "$val_file" | grep -q '^<?php$' || die "PHP 内容校验失败 $val_name"
            ;;
        *.sh)
            head -n 1 "$val_file" | grep -q '^#!/bin/bash$' || die "脚本内容校验失败 $val_name"
            ;;
        latest.json)
            grep -q '"tag_name"' "$val_file" \
                && grep -q '"html_url"' "$val_file" \
                && grep -q '"assets"' "$val_file" \
                || die "Release 数据校验失败 $val_name"
            ;;
    esac
}

while IFS='|' read -r item src; do
    [ -n "$item" ] || continue
    mkdir -p "$tmp/$(dirname "$item")"
    download "$src" "$tmp/$item"
    validate "$item" "$tmp/$item"
    chmod 644 "$tmp/$item"
done <<EOF
$SYNC_FILES
EOF

while IFS='|' read -r item src; do
    [ -n "$item" ] || continue
    mkdir -p "$TARGET/$(dirname "$item")"
    mv -f "$tmp/$item" "$TARGET/$item" || die "替换失败 $TARGET/$item"
    echo "已更新: $TARGET/$item"
done <<EOF
$SYNC_FILES
EOF

# 兼容从旧版 index.php 切换过来的站点，避免被 PHP 入口抢先解析
rm -f "$TARGET/index.php"

echo "完成: $TARGET"
