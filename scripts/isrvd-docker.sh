#!/bin/bash
set -euo pipefail

# isrvd 全容器化安装与管理；系统服务部署请使用 isrvd-system.sh。
# 用法: isrvd-docker.sh install [--data PATH] [--tag TAG] [--variant slim|caddy|apisix] [--publish PORT] [--cn|--global|--auto]

SERVICE_NAME="isrvd"
SERVICE_FILE="/etc/systemd/system/${SERVICE_NAME}.service"
INSTALL_DIR="/usr/local/isrvd"
DOCKER_NETWORK="sdnet"
DATA_DIR="/srv/isrvd"
MAIN_CONFIG_NAME="isrvd.yml"
LEGACY_CONFIG_NAME="conf/$MAIN_CONFIG_NAME"
PREFER_LEGACY_CONFIG=false
INSTALLER_LABEL="io.isrvd.installer"
SERVICE_AREA="auto"
DOCKER_VARIANT=""
DOCKER_TAG=""
DOCKER_IMAGE=""
DEPLOYMENT_ENV=()
DEPLOYMENT_MODE=""
PORTMAP_PUBLISH=()
CLEAR_PORTMAP_PUBLISH=false
DOWNLOAD_TMP_FILE=""
RELEASE_AREA=""
RELEASE_COUNTRY=""
RELEASE_SOURCE=""
ARCH=""
MIGRATE_MAIN_CONFIG=false
MAIN_CONFIG_TARGET_STATE=""
MAIN_CONFIG_ARCHIVE=""
IMAGE_CONFIG=""
EXTERNAL_MAIN_CONFIG=""
INSTALL_CONFIG_IN_PROGRESS=false
INSTALL_STATE_DIR=""
UPDATE_BACKUP=""

installer_exit() {
    local status="$1" id="" can_rollback=true
    trap - EXIT
    if [ -n "$UPDATE_BACKUP" ]; then
        restore_updated_container || echo "[error] Update rollback incomplete; check $UPDATE_BACKUP" >&2
        [ "$status" -ne 0 ] || status=1
    fi
    if [ -n "$INSTALL_STATE_DIR" ]; then
        if [ "$status" -ne 0 ] && [ -s "$INSTALL_STATE_DIR/cid" ]; then
            id=$(cat -- "$INSTALL_STATE_DIR/cid")
            if ! docker rm -f "$id" >/dev/null; then
                echo "[error] Failed to remove the newly created container" >&2
                can_rollback=false
            fi
        fi
        rm -f -- "$INSTALL_STATE_DIR/cid" && rmdir -- "$INSTALL_STATE_DIR" || status=1
    fi
    if [ "$INSTALL_CONFIG_IN_PROGRESS" = true ] && [ "$can_rollback" = true ]; then
        rollback_main_config || echo "[error] Main configuration rollback incomplete" >&2
        [ "$status" -ne 0 ] || status=1
    fi
    [ -z "$DOWNLOAD_TMP_FILE" ] || rm -f "$DOWNLOAD_TMP_FILE"
    exit "$status"
}

trap 'installer_exit "$?"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

fail() {
    echo "[error] $*" >&2
    exit 1
}

container_exists() {
    docker container inspect "$1" >/dev/null 2>&1
}

has_docker() {
    command -v docker >/dev/null 2>&1
}

assert_isrvd_container() {
    local owner image
    owner=$(docker inspect --format "{{index .Config.Labels \"$INSTALLER_LABEL\"}}" "$SERVICE_NAME")
    [ "$owner" != deployment ] || return 0
    image=$(docker inspect --format '{{.Config.Image}}' "$SERVICE_NAME")
    case "$owner:$image" in
        ':rehiy/isrvd:'*|'<no value>:rehiy/isrvd:'*|':docker.cnb.cool/rehiy/isrvd:'*|'<no value>:docker.cnb.cool/rehiy/isrvd:'*) return 0 ;;
        *) fail "Container $SERVICE_NAME is not owned by this installer" ;;
    esac
}

init_arch() {
    local machine
    machine=$(uname -m) || machine=""
    case "$machine" in
        x86_64|amd64) machine=amd64 ;;
        aarch64|arm64) machine=arm64 ;;
        armv7l|armhf) machine=arm ;;
        *) fail "Unsupported architecture: $machine" ;;
    esac
    ARCH="$(uname -s | tr '[:upper:]' '[:lower:]')-$machine"
}

parse_options() {
    local command="$1" gateway="" data=""
    shift
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --cn|--global|--auto) SERVICE_AREA="${1#--}" ;;
            --docker)
                [ "$command" = install ] || fail "--docker is only valid for install"
                ;;
            --caddy|--apisix)
                [ "$command" = install ] || fail "Gateway shortcuts are only valid for install"
                [ -z "$gateway" ] || fail "Choose only one gateway"
                gateway="${1#--}"
                ;;
            --data)
                [ "$command" = install ] || fail "--data is only valid for install"
                [ "$#" -ge 2 ] && [ -n "$2" ] || fail "--data requires a value"
                [ -z "$data" ] || fail "Specify --data only once"
                data="$2"
                shift
                ;;
            --publish)
                [ "$command" = install ] || [ "$command" = update ] || fail "--publish requires install or update"
                [ "$#" -ge 2 ] && [ -n "$2" ] || fail "--publish requires a Docker port mapping"
                PORTMAP_PUBLISH+=("$2")
                shift
                ;;
            --clear-publish)
                [ "$command" = update ] || fail "--clear-publish is only valid for update"
                CLEAR_PORTMAP_PUBLISH=true
                ;;
            --tag|--variant)
                [ "$command" = install ] || [ "$command" = update ] || fail "Image options require install or update"
                [ "$#" -ge 2 ] && [ -n "$2" ] || fail "$1 requires a value"
                if [ "$1" = --tag ]; then
                    [ -z "$DOCKER_TAG" ] || fail "Specify --tag only once"
                    DOCKER_TAG="$2"
                    [[ "$DOCKER_TAG" =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$ ]] || fail "Invalid Docker tag"
                else
                    [ -z "$DOCKER_VARIANT" ] || fail "Specify --variant only once"
                    case "$2" in slim|caddy|apisix) DOCKER_VARIANT="$2" ;; *) fail "--variant must be slim, caddy, or apisix" ;; esac
                fi
                shift
                ;;
            --systemd|--components) fail "System service deployment requires isrvd-system.sh" ;;
            --help|-h) print_usage; exit 0 ;;
            *) fail "Unknown $command option: $1" ;;
        esac
        shift
    done
    if [ "$command" != install ]; then
        if [ "$CLEAR_PORTMAP_PUBLISH" = true ] && [ "${#PORTMAP_PUBLISH[@]}" -gt 0 ]; then
            fail "--clear-publish cannot be used with --publish"
        fi
        if [ -n "$DOCKER_TAG" ] && [ -n "$DOCKER_VARIANT" ]; then
            validate_image_layout "$DOCKER_TAG" "$DOCKER_VARIANT"
        fi
        return 0
    fi
    [ -z "$gateway" ] || [ -z "$DOCKER_VARIANT" ] || [ "$gateway" = "$DOCKER_VARIANT" ] || fail "Conflicting image variants"
    DOCKER_VARIANT="${DOCKER_VARIANT:-$gateway}"
    if [ -z "$DOCKER_VARIANT" ]; then
        case "$DOCKER_TAG" in caddy|apisix) DOCKER_VARIANT="$DOCKER_TAG" ;; *) DOCKER_VARIANT=slim ;; esac
    fi
    DOCKER_TAG="${DOCKER_TAG:-$DOCKER_VARIANT}"
    validate_image_layout "$DOCKER_TAG" "$DOCKER_VARIANT"
    resolve_data_dir "${data:-$(default_data_dir)}"
}

# 未指定 --data 且仅旧默认目录 /srv/data 有主配置时沿用它。
default_data_dir() {
    if [ ! -e "$DATA_DIR/$MAIN_CONFIG_NAME" ] && [ ! -e "$DATA_DIR/$LEGACY_CONFIG_NAME" ] &&
        { [ -f "/srv/data/$MAIN_CONFIG_NAME" ] || [ -f "/srv/data/$LEGACY_CONFIG_NAME" ]; }; then
        echo "[info] Reusing existing data directory: /srv/data" >&2
        printf '%s' /srv/data
    else
        printf '%s' "$DATA_DIR"
    fi
}

resolve_data_dir() {
    local data="$1" install_dir resolved paths
    [[ "$data" = /* && "$data" != *:* && "$data" != *\\* && ! "$data" =~ [[:cntrl:]] && ! "$data" =~ (^|/)\.\.?(/|$) ]] \
        || fail "Data directory must be an absolute directory without dot segments, colons, backslashes or control characters"
    data=$(realpath -m -- "$data") || fail "Cannot resolve data directory (realpath is required)"
    install_dir=$(realpath -m -- "$INSTALL_DIR") || fail "Cannot resolve installation directory"
    [ "$data" != / ] || fail "Data directory must not use the root directory"
    [[ "$data" != "$install_dir" && "$data" != "$install_dir/"* && "$install_dir" != "$data/"* ]] \
        || fail "Data directory must not overlap the installation directory"
    [ ! -e "$data" ] || [ -d "$data" ] || fail "Data path is not a directory"
    paths=("$data/"{"$MAIN_CONFIG_NAME","$LEGACY_CONFIG_NAME",caddy,caddy/caddy.json,caddy/config,etcd,apisix/apisix.yaml,apisix/conf,apisix/cert,apisix/logs})
    resolved=$(realpath -m -- "${paths[@]}") || fail "Cannot resolve managed data paths"
    [ "$resolved" = "$(printf '%s\n' "${paths[@]}")" ] || fail "Managed data paths must not be redirected by symbolic links"
    DATA_DIR="$data"
}

restore_data_dir() {
    local source
    source=$(docker inspect --format '{{range .Mounts}}{{if and (eq .Destination "/data") (eq .Type "bind") .RW}}{{println .Source}}{{end}}{{end}}' "$SERVICE_NAME") \
        || fail "Cannot read the installed data mount"
    [[ -n "$source" && "$source" != *$'\n'* ]] || fail "Expected one writable /data bind mount"
    resolve_data_dir "$source"
}

validate_image_layout() {
    local tag="$1" variant="$2" expected=""
    case "$tag" in
        slim|latest) expected=slim ;;
        caddy|apisix) expected="$tag" ;;
    esac
    [ -z "$expected" ] || [ "$variant" = "$expected" ] || fail "Tag $tag requires --variant $expected"
}

resolve_release() {
    if [ -z "$RELEASE_AREA" ]; then
        RELEASE_AREA="$SERVICE_AREA"
        if [ "$RELEASE_AREA" = auto ]; then
            RELEASE_COUNTRY=$(curl -fsSL --connect-timeout 2 --max-time 5 -A "isrvd-installer" \
                "https://ipip.rehi.org/country_code" 2>/dev/null | tr -d '[:space:]') || RELEASE_COUNTRY=""
            [[ "$RELEASE_COUNTRY" =~ ^[A-Za-z]{2}$ ]] || RELEASE_COUNTRY=""
            RELEASE_COUNTRY="${RELEASE_COUNTRY^^}"
            RELEASE_AREA=global
            [ "$RELEASE_COUNTRY" != CN ] || RELEASE_AREA=cn
        fi
    fi
    if [ "$RELEASE_AREA" = cn ]; then
        RELEASE_SOURCE="CNB"
        DOCKER_IMAGE="docker.cnb.cool/rehiy/isrvd"
    else
        RELEASE_SOURCE="Docker Hub"
        DOCKER_IMAGE="rehiy/isrvd"
    fi
}

print_banner() {
    local area="$RELEASE_AREA"
    [ -z "$RELEASE_COUNTRY" ] || area="$area (country: $RELEASE_COUNTRY)"
    echo "=========================================="
    echo "  isrvd $1"
    echo "  Arch:    $ARCH"
    echo "  Area:    $area"
    echo "  Source:  $RELEASE_SOURCE"
    echo "=========================================="
}

prepare_deployment_env() {
    local mode="${ISRVD_MODE:-server}"
    mode="${mode,,}"
    case "$mode" in
        server|center) ;;
        agent) [ -n "${ISRVD_CENTER_URL:-}" ] && [ -n "${ISRVD_NODE_TOKEN:-}" ] \
                   || fail "Agent mode requires ISRVD_CENTER_URL and ISRVD_NODE_TOKEN"
               # 与 server/config/cluster.go 的校验一致；终端历史里脱敏的 *** 等无效值在安装前拦截。
               [ "${#ISRVD_NODE_TOKEN}" -ge 64 ] && [ "${#ISRVD_NODE_TOKEN}" -le 96 ] \
                   && [[ "$ISRVD_NODE_TOKEN" != *[[:space:]]* ]] \
                   || fail "ISRVD_NODE_TOKEN is invalid; copy the full connection token generated by the center (terminal history may mask it as ***)" ;;
        *) fail "ISRVD_MODE must be server, center, or agent" ;;
    esac
    DEPLOYMENT_MODE="$mode"
    DEPLOYMENT_ENV=("ISRVD_MODE=$mode")
    if [ "$mode" = agent ]; then
        DEPLOYMENT_ENV+=("ISRVD_CENTER_URL=$ISRVD_CENTER_URL" "ISRVD_NODE_TOKEN=$ISRVD_NODE_TOKEN")
    fi
}

ensure_docker_ready() {
    if ! has_docker; then
        resolve_release
        echo "[info] Installing Docker..."
        DOWNLOAD_TMP_FILE=$(mktemp)
        curl -fL --retry 3 --retry-delay 2 --connect-timeout 10 --progress-bar \
            -o "$DOWNLOAD_TMP_FILE" https://get.docker.com
        if [ "$RELEASE_AREA" = cn ]; then
            sh "$DOWNLOAD_TMP_FILE" --mirror Aliyun
        else
            sh "$DOWNLOAD_TMP_FILE"
        fi
    fi
    docker info >/dev/null 2>&1 || fail "Docker is not running or current environment cannot access Docker"
}

ensure_swarm_and_network() {
    local state addr driver attachable
    state=$(docker info --format '{{.Swarm.LocalNodeState}}')
    case "$state" in
        active) ;;
        inactive)
            addr=$(ip route get 1.1.1.1 2>/dev/null | awk '{ for (i = 1; i <= NF; i++) if ($i == "src") { print $(i + 1); exit } }') || addr=""
            echo "[info] Initializing Docker Swarm..."
            docker swarm init ${addr:+--advertise-addr "$addr"}
            ;;
        *) fail "Docker Swarm state is $state; cannot initialize automatically" ;;
    esac
    if docker network inspect "$DOCKER_NETWORK" >/dev/null 2>&1; then
        read -r driver attachable <<< "$(docker network inspect --format '{{.Driver}} {{.Attachable}}' "$DOCKER_NETWORK")"
        [ "$driver" = overlay ] && [ "$attachable" = true ] \
            || fail "Docker network $DOCKER_NETWORK must be an attachable overlay network"
    else
        echo "[info] Creating attachable overlay network: $DOCKER_NETWORK"
        docker network create --driver=overlay --attachable "$DOCKER_NETWORK"
    fi
}

# 升级时保留中控已有的额外 Docker 端口发布，镜像自己的入口由 run_isrvd_container 重建。
restore_portmap_publish() {
    local variant="$1" bindings container_port host_ip host_port
    bindings=$(docker inspect --format '{{range $port, $list := .HostConfig.PortBindings}}{{range $list}}{{printf "%s|%s|%s\n" $port .HostIp .HostPort}}{{end}}{{end}}' "$SERVICE_NAME") \
        || fail "Cannot read the previous center port mappings"
    while IFS='|' read -r container_port host_ip host_port; do
        case "$variant:$container_port:$host_port" in
            *::|*:8080/tcp:8080|caddy:80/tcp:80|caddy:443/tcp:443|apisix:9080/tcp:80|apisix:9443/tcp:443) continue ;;
        esac
        if [ -n "$host_ip" ]; then
            [[ "$host_ip" != *:* ]] || host_ip="[$host_ip]"
            PORTMAP_PUBLISH+=("$host_ip:$host_port:$container_port")
        else
            PORTMAP_PUBLISH+=("${host_port:+$host_port:}$container_port")
        fi
    done <<< "$bindings"
}

data_config_path() {
    if [ "$MIGRATE_MAIN_CONFIG" = false ] && [ -f "$DATA_DIR/$LEGACY_CONFIG_NAME" ] &&
        { [ "$PREFER_LEGACY_CONFIG" = true ] || [ ! -f "$DATA_DIR/$MAIN_CONFIG_NAME" ]; }; then
        printf '%s' "$LEGACY_CONFIG_NAME"
    else
        printf '%s' "$MAIN_CONFIG_NAME"
    fi
}

run_isrvd_container() {
    local variant="$1" image="$2" entry config
    local ports=() environment=() install_args=()
    for entry in "${DEPLOYMENT_ENV[@]}"; do
        environment+=(-e "$entry")
    done
    if [ -n "$INSTALL_STATE_DIR" ]; then
        install_args+=(--cidfile "$INSTALL_STATE_DIR/cid")
    fi
    # 对内置布局沿用已有文件。自定义镜像仍可提供自己的配置位置。
    config=$(data_config_path)
    if [ -n "$EXTERNAL_MAIN_CONFIG" ]; then
        environment+=(-e "$EXTERNAL_MAIN_CONFIG")
    elif [ -f "$DATA_DIR/$config" ]; then
        case "$IMAGE_CONFIG" in
            "ISRVD_CONFIG=/data/$MAIN_CONFIG_NAME"|"ISRVD_CONFIG=/data/$LEGACY_CONFIG_NAME")
                environment+=(-e "ISRVD_CONFIG=/data/$config")
                ;;
        esac
    fi
    [ "$DEPLOYMENT_MODE" = agent ] || ports+=(-p 8080:8080)
    for entry in "${PORTMAP_PUBLISH[@]}"; do
        ports+=(-p "$entry")
    done
    case "$variant" in
        caddy)  ports+=(-p 80:80 -p 443:443) ;;
        apisix) ports+=(-p 80:9080 -p 443:9443) ;;
    esac
    docker run -d \
        --name "$SERVICE_NAME" \
        --restart unless-stopped \
        --label "$INSTALLER_LABEL=deployment" \
        --label "io.isrvd.variant=$variant" \
        --network "$DOCKER_NETWORK" \
        "${ports[@]+"${ports[@]}"}" \
        -v "$DATA_DIR:/data" \
        -v /var/run/docker.sock:/var/run/docker.sock \
        "${install_args[@]+"${install_args[@]}"}" \
        "${environment[@]+"${environment[@]}"}" \
        "$image"
}

container_started() {
    sleep 3
    [ "$(docker inspect --format '{{.State.Running}}' "$SERVICE_NAME")" = true ] && return 0
    docker logs "$SERVICE_NAME" >&2 || true
    return 1
}

read_image_config() {
    IMAGE_CONFIG=$(docker image inspect --format '{{range .Config.Env}}{{if eq (index (split . "=") 0) "ISRVD_CONFIG"}}{{println .}}{{end}}{{end}}' "$1")
}

install() {
    [ ! -e "$SERVICE_FILE" ] && [ ! -d "$INSTALL_DIR" ] || fail "System service already installed; use isrvd-system.sh to manage it"
    prepare_deployment_env
    [ "$DEPLOYMENT_MODE" = center ] || [ "${#PORTMAP_PUBLISH[@]}" -eq 0 ] || fail "--publish requires center mode"
    ensure_docker_ready
    ! container_exists "$SERVICE_NAME" || fail "Container already exists; use update"
    ensure_swarm_and_network
    resolve_release
    DOCKER_IMAGE="$DOCKER_IMAGE:$DOCKER_TAG"
    print_banner "Docker Installer"
    echo "  Image:   $DOCKER_IMAGE"
    mkdir -p "$DATA_DIR"
    docker pull "$DOCKER_IMAGE"
    read_image_config "$DOCKER_IMAGE"
    if needs_main_config_migration; then
        plan_main_config_migration
        INSTALL_CONFIG_IN_PROGRESS=true
        stage_main_config || fail "Cannot stage the main configuration"
    fi
    INSTALL_STATE_DIR=$(mktemp -d)
    run_isrvd_container "$DOCKER_VARIANT" "$DOCKER_IMAGE"
    container_started || fail "isrvd container exited unexpectedly"
    if [ "$MIGRATE_MAIN_CONFIG" = true ]; then
        finish_main_config_migration || fail "isrvd did not complete main configuration migration"
    fi
    INSTALL_CONFIG_IN_PROGRESS=false
    cat <<EOF
[info] Installation complete
  Container: $SERVICE_NAME
  Data:      $DATA_DIR
  Config:    $DATA_DIR/$(data_config_path)
  Mode:      $DEPLOYMENT_MODE
EOF
    if [ "$DEPLOYMENT_MODE" = agent ]; then
        echo "  Access:    Open this node from the center console"
    else
        echo "  Web UI:    http://127.0.0.1:8080"
    fi
    if [ "$DEPLOYMENT_MODE" = center ]; then
        echo "  Portmap:   Set the rule’s listen IP to 0.0.0.0 and publish the required Docker ports with update --publish"
    fi
}

update() {
    local old_image variant previous_variant entry environment tag
    local backup="$SERVICE_NAME-update-backup"
    has_docker && docker info >/dev/null 2>&1 || fail "Docker is unavailable"
    container_exists "$SERVICE_NAME" || fail "Not installed; use install first (system service deployments use isrvd-system.sh)"
    ! container_exists "$backup" || fail "Container $backup already exists; resolve it before updating"
    assert_isrvd_container
    restore_data_dir
    environment=$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$SERVICE_NAME") \
        || fail "Cannot read the previous isrvd container environment"
    DEPLOYMENT_MODE=server
    while IFS= read -r entry; do
        case "$entry" in
            ISRVD_MODE=*)
                DEPLOYMENT_MODE="${entry#*=}"
                DEPLOYMENT_ENV+=("$entry")
                ;;
            ISRVD_CENTER_URL=*|ISRVD_NODE_TOKEN=*) DEPLOYMENT_ENV+=("$entry") ;;
            "ISRVD_CONFIG=/data/$LEGACY_CONFIG_NAME") PREFER_LEGACY_CONFIG=true ;;
            "ISRVD_CONFIG=/data/$MAIN_CONFIG_NAME"|ISRVD_CONFIG=) ;;
            ISRVD_CONFIG=*) EXTERNAL_MAIN_CONFIG="$entry" ;;
        esac
    done <<< "$environment"
    if [ "$DEPLOYMENT_MODE" != center ]; then
        [ "${#PORTMAP_PUBLISH[@]}" -eq 0 ] || fail "--publish requires center mode"
        [ "$CLEAR_PORTMAP_PUBLISH" = false ] || fail "--clear-publish requires center mode"
    fi
    old_image=$(docker inspect --format '{{.Config.Image}}' "$SERVICE_NAME")
    previous_variant=$(docker inspect --format '{{index .Config.Labels "io.isrvd.variant"}}' "$SERVICE_NAME")
    case "$previous_variant" in
        slim|caddy|apisix) ;;
        *) previous_variant="${old_image##*:}" ;;
    esac
    [ "$previous_variant" != latest ] || previous_variant=slim
    variant="$DOCKER_VARIANT"
    if [ -z "$variant" ]; then
        case "$DOCKER_TAG" in
            slim|latest) variant=slim ;;
            caddy|apisix) variant="$DOCKER_TAG" ;;
            *) variant="$previous_variant" ;;
        esac
    fi
    case "$variant" in
        slim|caddy|apisix) ;;
        *) fail "Unknown image layout; specify --variant slim, caddy, or apisix" ;;
    esac
    tag="${DOCKER_TAG:-${old_image##*:}}"
    validate_image_layout "$tag" "$variant"
    ensure_swarm_and_network
    resolve_release
    DOCKER_IMAGE="$DOCKER_IMAGE:$tag"
    print_banner "Docker Updater"
    echo "  Image:   $DOCKER_IMAGE"
    docker pull "$DOCKER_IMAGE"
    read_image_config "$DOCKER_IMAGE"
    if needs_main_config_migration; then plan_main_config_migration; fi
    if [ "$DEPLOYMENT_MODE" = center ] && [ "$CLEAR_PORTMAP_PUBLISH" = false ] && [ "${#PORTMAP_PUBLISH[@]}" -eq 0 ]; then
        restore_portmap_publish "$previous_variant"
    fi
    UPDATE_BACKUP="$backup"
    docker rename "$SERVICE_NAME" "$backup"
    docker stop "$backup" || fail "Cannot stop the previous container"
    if [ "$MIGRATE_MAIN_CONFIG" = true ]; then
        stage_main_config || fail "Cannot stage the main configuration"
    fi
    if [ "$previous_variant" = apisix ]; then
        preserve_apisix_data "$backup" || fail "Cannot preserve previous APISIX data"
    fi
    if has_legacy_gateway_config "$variant"; then
        migrate_legacy_config "$variant" || fail "Cannot migrate legacy $variant config"
    fi
    run_isrvd_container "$variant" "$DOCKER_IMAGE" && container_started || fail "Cannot start the updated container"
    if [ "$MIGRATE_MAIN_CONFIG" = true ]; then
        finish_main_config_migration || fail "isrvd did not complete main configuration migration"
    fi
    UPDATE_BACKUP=""
    docker rm "$backup"
    if has_legacy_gateway_config "$variant"; then cleanup_legacy_config "$variant"; fi
    echo "[info] Docker deployment updated: $DOCKER_IMAGE"
}

restore_updated_container() {
    if ! container_exists "$UPDATE_BACKUP"; then
        return 0
    fi
    echo "[error] Update failed; restoring previous container" >&2
    if container_exists "$SERVICE_NAME"; then
        docker rm -f "$SERVICE_NAME" >/dev/null || return 1
    fi
    if [ "$MIGRATE_MAIN_CONFIG" = true ]; then rollback_main_config || return 1; fi
    docker rename "$UPDATE_BACKUP" "$SERVICE_NAME" && docker start "$SERVICE_NAME"
}

uninstall() {
    if ! has_docker; then
        echo "[info] Docker deployment is not installed"
        return
    fi
    docker info >/dev/null 2>&1 || fail "Docker is unavailable; refusing an incomplete uninstall"
    if ! container_exists "$SERVICE_NAME"; then
        echo "[info] Docker deployment is not installed; system service deployments use isrvd-system.sh"
        return
    fi
    assert_isrvd_container
    restore_data_dir
    docker rm -f "$SERVICE_NAME"
    echo "[info] Docker deployment removed; data preserved: $DATA_DIR"
}

print_usage() {
    cat <<EOF
Usage: $0 install [--data PATH] [--tag TAG] [--variant slim|caddy|apisix] [--publish PORT] [--cn|--global|--auto]
       $0 update [--tag TAG] [--variant slim|caddy|apisix] [--publish PORT | --clear-publish] [--cn|--global|--auto]
       $0 uninstall

Fully containerized deployment only. For systemd + component containers, use isrvd-system.sh.
Tags default to slim/caddy/apisix; --caddy/--apisix select the matching all-in-one image.
Custom tags must exist in the selected registry; use --variant for their port layout.
Built-in slim/latest/caddy/apisix tags must match --variant on both install and update.
Updates preserve the installed tag and role unless --tag changes the image.
Sources: --auto (default), --cn (CNB), --global (Docker Hub).
Installs initialize Swarm and create the attachable overlay network sdnet.

Install reads exported environment variables:
  ISRVD_MODE          server (default), center, or agent
  ISRVD_CENTER_URL    Required for agent
  ISRVD_NODE_TOKEN    Required for agent
Agents do not publish 8080. For center port forwarding, set the rule’s listen IP to 0.0.0.0
and pass Docker mappings with repeatable --publish (e.g. --publish 20022:20022).
Update preserves existing extra mappings by default. Use --publish to specify
the full list of extra mappings, or --clear-publish to remove them all.
The built-in Web and gateway port mappings are kept.
--data PATH selects all installer-managed persistent files on install (default: /srv/isrvd), mounted at /data.
Layout: isrvd.yml, caddy/{caddy.json,config}, etcd/, apisix/{apisix.yaml,conf,cert,logs}.
Install and update migrate conf/isrvd.yml when the target image defaults to /data/isrvd.yml.
Conflicting files stop the upgrade before shutdown. Existing external config sources are preserved.
Without --data, /srv/data is reused if only it has a main config.
Update moves legacy conf/caddy.json and conf/apisix.yaml into caddy/ and apisix/ after the new container starts.
Data paths must be absolute, non-root, outside $INSTALL_DIR, and managed subpaths must not redirect via symlinks.
Updates restore the actual /data bind mount; --data does not migrate an existing deployment.
Docker daemon storage, explicit external paths and etcd key namespaces are not rewritten.
Data: $DATA_DIR.
Uninstall preserves the actual configuration and data directory, system services and components.
EOF
}

main() {
    local command="${1:-}"
    case "$command" in
        --help|-h) print_usage; return ;;
        install|update|uninstall) shift ;;
        download) fail "Binary downloads require isrvd-system.sh download" ;;
        *) print_usage; return 1 ;;
    esac
    if [ "$command" = uninstall ] && [ "$#" -gt 0 ]; then
        case "$1" in --help|-h) print_usage; return ;; esac
        fail "Uninstall does not accept options"
    fi
    parse_options "$command" "$@"
    [ "$EUID" -eq 0 ] || fail "Please run as root"
    [ "$command" = uninstall ] || init_arch
    "$command"
}

# ------------------------------------------
# 旧配置迁移与回滚
# ------------------------------------------

needs_main_config_migration() {
    [ -z "$EXTERNAL_MAIN_CONFIG" ] && [ "$IMAGE_CONFIG" = "ISRVD_CONFIG=/data/$MAIN_CONFIG_NAME" ] &&
        [ -e "$DATA_DIR/$LEGACY_CONFIG_NAME" ]
}

# Standalone installer: keep these file operations in sync with isrvd-system.sh.
plan_main_config_migration() {
    local legacy="$DATA_DIR/$LEGACY_CONFIG_NAME" target="$DATA_DIR/$MAIN_CONFIG_NAME"
    [ -f "$legacy" ] && [ ! -L "$legacy" ] || fail "Expected a regular config file: $legacy"
    if [ -e "$target" ] && { [ ! -f "$target" ] || [ -L "$target" ] || ! cmp -s -- "$legacy" "$target"; }; then
        fail "Main configs differ or $target is invalid; resolve $legacy and $target before continuing"
    fi
    MIGRATE_MAIN_CONFIG=true
}

stage_main_config() {
    local legacy="$DATA_DIR/$LEGACY_CONFIG_NAME" target="$DATA_DIR/$MAIN_CONFIG_NAME" tmp
    [ -f "$legacy" ] && [ ! -L "$legacy" ] || return 1
    if [ -e "$target" ]; then
        [ -f "$target" ] && [ ! -L "$target" ] && cmp -s -- "$legacy" "$target" || return 1
        chmod 600 "$target" || return 1
        MAIN_CONFIG_TARGET_STATE=existing
        return 0
    fi
    tmp=$(mktemp "$DATA_DIR/.isrvd-config.XXXXXX") || return 1
    if cat -- "$legacy" > "$tmp" && ln -T -- "$tmp" "$target"; then
        MAIN_CONFIG_TARGET_STATE=created
        rm -f -- "$tmp"
    else
        rm -f -- "$tmp"
        return 1
    fi
}

archive_main_config() {
    local legacy="$DATA_DIR/$LEGACY_CONFIG_NAME"
    MAIN_CONFIG_ARCHIVE=$(mktemp "$legacy.migrated.XXXXXX") || return 1
    mv -fT -- "$legacy" "$MAIN_CONFIG_ARCHIVE" && chmod 600 "$MAIN_CONFIG_ARCHIVE" || return 1
    echo "[info] Migrated main configuration; backup: $MAIN_CONFIG_ARCHIVE"
}

rollback_main_config() {
    local legacy="$DATA_DIR/$LEGACY_CONFIG_NAME" target="$DATA_DIR/$MAIN_CONFIG_NAME" tmp
    if [ -n "$MAIN_CONFIG_ARCHIVE" ]; then
        if [ -e "$legacy" ]; then
            rm -f -- "$MAIN_CONFIG_ARCHIVE" || return 1
        else
            mv -fT -- "$MAIN_CONFIG_ARCHIVE" "$legacy" || return 1
        fi
    fi
    case "$MAIN_CONFIG_TARGET_STATE" in
        created) rm -f -- "$target" ;;
        existing)
            cmp -s -- "$legacy" "$target" && return 0
            tmp=$(mktemp "$DATA_DIR/.isrvd-config.XXXXXX") || return 1
            if ! { cat -- "$legacy" > "$tmp" && mv -fT -- "$tmp" "$target"; }; then
                rm -f -- "$tmp"
                return 1
            fi
            ;;
    esac
}

# 一体化镜像的 runit 可能先启动。确认 isrvd 进程稳定后再归档旧配置。
main_config_ready() {
    local attempt pid previous=""
    for ((attempt=0; attempt<90; attempt++)); do
        pid=$(docker top "$SERVICE_NAME" -eo pid,args 2>/dev/null | awk '$2 == "/usr/local/bin/isrvd" { print $1; exit }') || pid=""
        if [ -n "$pid" ] && [ "$pid" = "$previous" ]; then return 0; fi
        previous="$pid"
        sleep 1
    done
    docker logs "$SERVICE_NAME" >&2 || true
    return 1
}

finish_main_config_migration() {
    main_config_ready && archive_main_config
}

# ------------------------------------------
# 旧版网关数据迁移
# ------------------------------------------

preserve_apisix_data() {
    local previous="$1" stage dir
    mkdir -p "$DATA_DIR/apisix" || return 1
    stage=$(mktemp -d "$DATA_DIR/.apisix-migration.XXXXXX") || return 1
    for dir in conf cert logs; do
        mkdir -p "$stage/$dir" "$DATA_DIR/apisix/$dir" || return 1
        if ! docker cp "$previous:/usr/local/apisix/$dir/." "$stage/$dir" || \
            ! { tar -C "$stage/$dir" -cf - . | tar -C "$DATA_DIR/apisix/$dir" --skip-old-files -xf -; }; then
            echo "[error] Cannot preserve APISIX $dir; migration snapshot retained: $stage" >&2
            return 1
        fi
    done
    rm -rf -- "$stage"
}

declare -A LEGACY_CONFIG_FILE=([caddy]=caddy.json [apisix]=apisix.yaml)

has_legacy_gateway_config() {
    local file="${LEGACY_CONFIG_FILE[$1]:-}"
    [ -n "$file" ] && { [ -e "$DATA_DIR/conf/$file" ] || [ -L "$DATA_DIR/conf/$file" ]; }
}

# conf/{caddy.json,apisix.yaml} -> caddy/、apisix/：启动前复制，新容器启动后才删旧副本（失败回滚仍需旧文件）。
migrate_legacy_config() {
    local variant="$1" file="${LEGACY_CONFIG_FILE[$1]:-}"
    [ -n "$file" ] && [ -f "$DATA_DIR/conf/$file" ] && [ ! -L "$DATA_DIR/conf/$file" ] && [ ! -e "$DATA_DIR/$variant/$file" ] || return 0
    mkdir -p "$DATA_DIR/$variant" && cp -p -- "$DATA_DIR/conf/$file" "$DATA_DIR/$variant/$file"
}

cleanup_legacy_config() {
    local variant="$1" file="${LEGACY_CONFIG_FILE[$1]:-}"
    [ -n "$file" ] && [ -f "$DATA_DIR/$variant/$file" ] || return 0
    rm -f -- "$DATA_DIR/conf/$file" || echo "[warn] Could not remove $DATA_DIR/conf/$file" >&2
}

main "$@"
