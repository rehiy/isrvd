# 镜像入口共用的配置初始化与首次启动提示。

install_default() {
    if [ ! -f "$2" ]; then
        echo "[init] Creating default config: $2"
        cp "$1" "$2"
    else
        echo "[init] Using existing config: $2"
    fi
}

init_isrvd_config() {
    local default="$1/isrvd.yml" legacy="$1/conf/isrvd.yml" template="$2"
    ISRVD_LOCAL_CONFIG=""
    case "${ISRVD_CONFIG:-}" in
        ""|"$default"|"$legacy"|file://"$default"|file://"$legacy") ;;
        *) return 0 ;;
    esac
    ISRVD_LOCAL_CONFIG="$default"
    if [ -e "$legacy" ] &&
        { [ "${ISRVD_CONFIG:-}" = "$legacy" ] || [ "${ISRVD_CONFIG:-}" = "file://$legacy" ] || [ ! -e "$default" ]; }; then
        ISRVD_LOCAL_CONFIG="$legacy"
    fi
    if [ -e "$ISRVD_LOCAL_CONFIG" ] && [ ! -f "$ISRVD_LOCAL_CONFIG" ]; then
        echo "[error] Expected a regular config file: $ISRVD_LOCAL_CONFIG" >&2
        return 1
    fi
    install_default "$template" "$ISRVD_LOCAL_CONFIG"
    chmod 600 "$ISRVD_LOCAL_CONFIG"
    case "${ISRVD_CONFIG:-}" in
        file://*) export ISRVD_CONFIG="file://$ISRVD_LOCAL_CONFIG" ;;
        *) export ISRVD_CONFIG="$ISRVD_LOCAL_CONFIG" ;;
    esac
}

print_default_password_notice() {
    if [ -n "$1" ] && grep -q 'password: admin' "$1" 2>/dev/null; then
        echo "=========================================="
        echo "  首次启动 - 默认密码为 admin"
        echo "=========================================="
        echo "  isrvd 管理员用户: admin"
        echo "  isrvd 管理员密码: admin"
        echo ""
        echo "  请登录后立即修改密码"
        echo "=========================================="
    fi
}
