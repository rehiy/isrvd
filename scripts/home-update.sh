#!/bin/sh
# 更新服务器上的 iSrvd 首页目录（BusyBox sh + wget）
#
# 用法：
#   sh home-update.sh [目标目录]
#
# 默认目标目录：/var/www/default/com.rehiy.isrvd
# 可选环境变量：BASE_URL 覆盖上游地址，TIMEOUT 覆盖 wget 超时（秒）
#
# 说明：
#   - 仅替换仓库中维护的首页文件，不清理目录，保留运行时缓存
#     （install/*.sh、update/latest.json 等仍由 PHP 代理自行刷新）。
#   - 先全部下载并校验到临时目录，全部通过后再逐个原子替换，避免半更新。

set -eu

TARGET="${1:-/var/www/default/com.rehiy.isrvd}"
BASE_URL="${BASE_URL:-https://raw.githubusercontent.com/rehiy/isrvd/refs/heads/master/build/home-page}"
TIMEOUT="${TIMEOUT:-15}"

FILES="
index.html
logo.svg
install/index.php
update/index.php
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
    val_file=$1
    case "$val_file" in
        *.php)
            # 防止把上游 404/错误页写成 PHP 入口
            head -c 5 "$val_file" | grep -q '^<?php$' || die "PHP 内容校验失败 $val_file"
            ;;
    esac
}

for file in $FILES; do
    subdir=$(dirname "$file")
    mkdir -p "$tmp/$subdir"
    download "$BASE_URL/$file" "$tmp/$file"
    validate "$tmp/$file"
    chmod 644 "$tmp/$file"
done

for file in $FILES; do
    mkdir -p "$TARGET/$(dirname "$file")"
    mv -f "$tmp/$file" "$TARGET/$file" || die "替换失败 $TARGET/$file"
    echo "已更新: $TARGET/$file"
done

# 兼容从旧版 index.php 切换过来的站点，避免被 PHP 入口抢先解析
rm -f "$TARGET/index.php"

echo "完成: $TARGET"
