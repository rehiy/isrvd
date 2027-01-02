---
name: isrvd-ops
description: 通过 isrvd API 进行容器部署、服务管理、镜像操作、路由配置、文件管理等运维操作。当用户要求"部署服务"、"管理容器"、"拉取/推送镜像"、"配置路由"、"管理 Swarm"、"Compose 部署"、"文件管理"、"Web 终端"等运维任务时使用此 Skill。
---

# isrvd 运维 Skill

## 快速开始

推荐按 **Python → Node.js** 的顺序选择脚本；仅当 Python 和 Node.js 都不可用时，才使用 Bash 版兜底。三者共用 `~/.config/isrvd/profile.json`。

脚本的 URL 参数必须填写从域名到 API 根路径的完整地址（`<api_root>`），例如 `https://gateway.example.invalid/isrvd/api`，不要只填域名；业务路径仍使用 `/docker/containers` 这类以 `/` 开头的相对路径。默认认证方式是 `Authorization: Bearer <API_TOKEN>`；前置网关要求其他请求头时可设置 `ISRVD_AUTH_HEADER`（如 `token` 会发送 `token: <API_TOKEN>`），但 isrvd 本身只识别 `Authorization: Bearer`，自定义头需由前置网关转换。

**首选：Python 标准库版**（无 `curl`/`jq` 依赖）

```bash
python3 ./scripts/api.py token "$API_ROOT" "$TOKEN"
python3 ./scripts/api.py get "/docker/containers"
python3 ./scripts/api.py post "/docker/container" '{"image":"...","name":"..."}'
```

**备选：Node.js 内置库版**（无 `curl`/`jq` 依赖）

```bash
node ./scripts/api.js token "$API_ROOT" "$TOKEN"
node ./scripts/api.js get "/docker/containers"
node ./scripts/api.js post "/docker/container" '{"image":"...","name":"..."}'
```

**备选：Bash 版**（`python3` 与 `node` 都不可用时使用，支持 `isrvd_get` / `source` 交互式调用）

```bash
source ./scripts/api.sh

# 认证方式（优先使用环境变量，自动保存到 ~/.config/isrvd/profile.json）
isrvd_token "$API_ROOT" "$TOKEN"
# 或
isrvd_login "$API_ROOT" "$ISRVD_USERNAME" "$ISRVD_PASSWORD"

isrvd_get "/docker/containers"
isrvd_post "/docker/container" '{"image":"...","name":"..."}'
```

脚本默认提取统一响应中的 `.payload`（`upload` 输出完整响应）；数组对象会自动转为紧凑表格。Python/Node 版支持简单 selector（如 `.content`、`.a.b.0`），字符串结果带引号；另有 `login`、`whoami`、`status`、`logout`、`upload` 等子命令，用法见脚本帮助（`help` / `isrvd_help` / `--help`）。

后文工作流示例使用 Bash 函数写法（`isrvd_get` 等），对应 Python/Node 的 `get` / `post` / `put` / `patch` / `delete` / `upload` 子命令；含 `jq` 的 Compose 示例需安装 `jq`，Python/Node 可直接传 JSON。

Bash 版可在 selector 位置传 `--raw`（例如 `isrvd_post "/copilot/agui" '<RunAgentInput JSON>' --raw`），直接输出 SSE/文本，不经过 JSON 解析，需 curl 7.76.0+。

**⚠️ 操作规范（必须遵守）：**
1. **禁止硬编码**：不要假设任何 IP、端口、路径、容器名——全部通过 API 查询或环境变量获取
2. **禁止 base64**：不要用 base64 编码内容写入文件，使用 `isrvd_put "/filer/file"` 或 `isrvd_upload`
3. **filer 路径 ≠ 宿主机路径**：volume mount 的 hostPath 必须是宿主机真实路径，先通过 inspect isrvd 容器确认映射关系，见 [references/system/filer.md](references/system/filer.md)
4. **不要重复重建容器**：静态文件更新直接写 filer 即可，容器无需重建；只有初次部署或更换镜像时才需要重建

---

## 文档索引

按使用场景查找对应文档：

| 模块 | 文档 | 说明 |
|------|------|------|
| 概览 | [references/overview.md](references/overview.md) | 启动聚合、服务探测、系统版本、监控数据 |
| 网关监控 | [references/overview.md](references/overview.md#网关监控monitor-模块) | `/monitor/apisix`、`/monitor/caddy` 最新采样与历史 |
| Swarm 监控 | [references/swarm/services.md](references/swarm/services.md#查询服务资源) | `/monitor/swarm` 服务 CPU 与内存采样及历史 |
| 日志 | [容器日志](references/docker/containers.md#容器日志)、[Swarm 服务日志](references/swarm/services.md#服务日志) | 同一 `/logs` 路由：默认返回 JSON 快照，发送 `Accept: text/event-stream` 获取实时日志 |
| 容器 | [references/docker/containers.md](references/docker/containers.md) | 容器 CRUD、日志、终端 |
| 镜像 | [references/docker/images.md](references/docker/images.md) | 镜像搜索/拉取/构建/推送 |
| 网络 | [references/docker/networks.md](references/docker/networks.md) | Docker 网络管理 |
| 数据卷 | [references/docker/volumes.md](references/docker/volumes.md) | Docker 数据卷管理 |
| 仓库 | [references/docker/registries.md](references/docker/registries.md) | 镜像仓库配置 |
| Swarm | [references/swarm/info.md](references/swarm/info.md) | 集群、节点、节点标签管理、节点运行服务、令牌 |
| Swarm | [references/swarm/services.md](references/swarm/services.md) | 服务部署/扩缩容/更新 |
| Swarm | [references/swarm/tasks.md](references/swarm/tasks.md) | 任务列表 |
| Compose | [references/compose.md](references/compose.md) | Docker Compose / Swarm Stack 部署、重部署、部署记录与历史配置 |
| APISIX | [references/apisix/routes.md](references/apisix/routes.md) | 路由 CRUD、启用/禁用、指标开关 |
| APISIX | [references/apisix/upstreams.md](references/apisix/upstreams.md) | 上游、负载均衡 |
| APISIX | [references/apisix/consumers.md](references/apisix/consumers.md) | Consumer、完整 Token 读取/签发、访问授权 |
| APISIX | [references/apisix/ssl.md](references/apisix/ssl.md) | SSL 证书、PluginConfig、插件列表 |
| Caddy | [references/caddy/routes.md](references/caddy/routes.md) | 路由 CRUD、插入位置与执行顺序（反向代理/静态文件） |
| Caddy | [references/caddy/servers.md](references/caddy/servers.md) | 服务（srv0 等）增删改查 |
| Caddy | [references/caddy/certs.md](references/caddy/certs.md) | SSL 证书管理 |
| Caddy | [references/caddy/config.md](references/caddy/config.md) | 全局配置、原始 JSON 配置、指标开关 |
| Caddy | [references/caddy/basic-auth.md](references/caddy/basic-auth.md) | 路由 Basic Auth 账号 |
| 监控指标 | [references/metrics.md](references/metrics.md) | APISIX / Caddy / 本机 / 容器监控指标出口与状态 |
| 系统 | [references/system/config.md](references/system/config.md) | 系统配置、配置/业务数据存储、重载、故障告警、审计日志 |
| 系统 | [references/system/account.md](references/system/account.md) | 登录、成员管理、API Token |
| 系统 | [references/system/filer.md](references/system/filer.md) | 文件管理、上传下载、压缩解压 |
| 系统 | [references/system/cron.md](references/system/cron.md) | 计划任务 |
| 远程管理 | [references/remote/hosts.md](references/remote/hosts.md) | 主机/凭据管理、SSH 终端与 RDP、VNC 桌面 |
| 远程管理 | [references/remote/sftp.md](references/remote/sftp.md) | SFTP 远程文件管理 |
| 节点 | [references/node/nodes.md](references/node/nodes.md) | 集中管理：通道状态与连接协商、创建节点与 token、接入/吊销/删除、端口转发（中控监听 TCP/UDP 端口并转发到节点）、以节点视角访问（仅 center 模式，按路由权限授权） |
| 本机进程 | [references/local.md](references/local.md) | 进程列表、终止进程 |
| 终端 | [references/shell.md](references/shell.md) | Web Shell（本地终端） |
| Copilot | [references/copilot.md](references/copilot.md) | 接口目录与 AG-UI 对话 |

> 📌 各文档中包含完整的 API 端点列表、请求/响应字段说明和示例。

---

## 决策树

```
用户需求
├── 部署/创建
│   ├── 单个容器        → references/docker/containers.md
│   ├── 多容器应用(单机) → references/compose.md §Docker Compose
│   ├── 集群服务(Stack)  → references/compose.md §Swarm Compose
│   ├── 集群服务(单服务) → references/swarm/services.md
│   ├── 配置 APISIX 路由 → references/apisix/routes.md
│   ├── 读取/签发完整 Token → references/apisix/consumers.md（独立权限）
│   ├── 配置 Caddy 路由  → references/caddy/routes.md
│   └── 创建 Caddy 服务  → references/caddy/servers.md
│
├── 更新/变更
│   ├── 管理 Swarm 节点标签 → references/swarm/info.md（读取节点版本后整体替换标签）
│   ├── 更新/接管 Compose 项目 → references/compose.md (project 标签聚合、redeploy + serviceName/image)
│   ├── 恢复 Compose 历史配置 → references/compose.md（history + revision，确认后重部署）
│   ├── 更新容器镜像     → references/docker/images.md (拉取) + references/docker/containers.md (重建)
│   ├── 扩缩容           → references/swarm/services.md
│   ├── 重新部署         → references/swarm/services.md (action: force-update)
│   ├── 修改路由/上游    → references/apisix/routes.md 或 references/apisix/upstreams.md
│   ├── 修改 Caddy 路由  → references/caddy/routes.md（更新走 /config/ 条件写入）
│   ├── 调整 Caddy 路由顺序 / 通配符遮挡 → references/caddy/routes.md（快照版本 + 插入/移动）
│   ├── 修改 Caddy 服务  → references/caddy/servers.md
│   ├── 修改 Caddy 全局选项 → references/caddy/config.md (PUT /caddy/global)
│   ├── 管理 Caddy Basic Auth → references/caddy/basic-auth.md
│   └── 修改系统配置     → references/system/config.md
│
├── 查询/监控
│   ├── 容器/镜像/网络/卷 → references/docker/ 下对应文件
│   ├── 集群/服务/任务    → references/swarm/ 下对应文件
│   ├── 节点运行服务     → references/swarm/info.md（/swarm/node/NODE_ID/services）
│   ├── 路由/上游/插件    → references/apisix/ 下对应文件
│   ├── Caddy 路由/服务/配置 → references/caddy/ 下对应文件
│   ├── 系统状态          → references/overview.md
│   ├── 监控历史数据      → references/overview.md (since=3600|21600|43200|86400)
│   ├── APISIX/Caddy 请求、流量、延迟趋势 → references/overview.md §网关监控（/monitor/apisix、/monitor/caddy）
│   ├── Swarm 服务 CPU 与内存趋势 → references/swarm/services.md §查询服务资源（/monitor/swarm）
│   ├── 容器/任务/证书故障告警 → references/system/config.md §应用故障告警
│   ├── 日志快照 / 实时跟随 → references/docker/containers.md §容器日志 或 references/swarm/services.md §服务日志
│   ├── 文件管理         → references/system/filer.md
│   ├── 主机进程         → references/local.md
│   └── 受管节点及通道状态 → references/node/nodes.md (GET /node/nodes，仅 center 模式)
│
├── 删除/清理
│   ├── 容器/镜像/网络/卷 → references/docker/ 下对应文件（action=remove）
│   ├── Swarm 服务        → references/swarm/services.md（action=remove）
│   ├── 路由/消费者       → references/apisix/routes.md 或 references/apisix/consumers.md
│   ├── Caddy 路由        → references/caddy/routes.md (DELETE /caddy/route/:index)
│   ├── Caddy 服务        → references/caddy/servers.md (DELETE /caddy/server/<ID>)
│   └── 终止进程          → references/local.md (POST /local/process/:pid/kill)
│
└── 管理
    ├── 镜像仓库         → references/docker/registries.md
    ├── 成员/权限/Token/OIDC/TOTP 2FA → references/system/account.md
    ├── 文件管理         → references/system/filer.md
    ├── 计划任务         → references/system/cron.md
    ├── 指标出口与状态；网关指标开关 → references/metrics.md（开关路由见 caddy/config.md、apisix/routes.md）
    ├── 远程主机管理     → references/remote/hosts.md
    ├── SFTP 远程文件    → references/remote/sftp.md
    ├── 创建/接入/吊销受管节点 → references/node/nodes.md
    ├── 把节点端口转发到中控（TCP/UDP）→ references/node/nodes.md §配置端口转发
    ├── 操作某个受管节点 → references/node/nodes.md §以节点视角访问（API 根路径加 /n/<节点ID>）
    ├── 部署中控/受管机   → multi-node.md
    ├── 路由权限点/匿名路由 → permissions.md
    ├── GPU 监控         → gpu-monitoring.md
    ├── Shell 终端       → references/shell.md (GET /shell WebSocket)
    ├── RDP 桌面        → references/remote/hosts.md (GET /remote/rdp/:id WebSocket)
    ├── VNC 桌面        → references/remote/hosts.md (GET /remote/vnc/:id WebSocket)
    └── SSH 终端     → references/remote/hosts.md (GET /remote/ssh/:id WebSocket)
```

---

## 配置重载

isrvd 支持运行时重载，无需重启进程：

- **etcd 配置变更**：自动触发重载，无需手动操作
- **`PUT /system/config` 保存配置**：保存后触发重载
- **SIGHUP 信号**：手动触发，适用于本地文件配置场景

```bash
kill -HUP $(pgrep isrvd)
```

触发行为：取消进行中的请求 → 重新加载配置（失败则保留旧配置）→ 重新初始化各业务服务，服务恢复后 API 立即生效。

### 服务不可用时的行为

服务初始化失败时，对应模块路由返回 `503`：

```json
{"success": false, "message": "查询 APISIX 路由列表服务不可用"}
```

重载进行中的新请求也会直接返回 `503`（`message` 为 `服务正在重载`），稍后重试即可。

---

## 常见工作流

> 以下示例中的路径、IP、端口、容器名等**仅为格式参考**，实际值必须通过 API 查询获取。

### 健康检查

```bash
isrvd_get "/overview/bootstrap"
isrvd_get "/monitor/host?since=3600"
isrvd_get "/docker/containers"
isrvd_get "/swarm/services"
```

### 拉取镜像并创建容器

```bash
isrvd_post "/docker/image/pull" '{"image":"<IMAGE>"}'
isrvd_post "/docker/container" '{"image":"<IMAGE>","name":"<NAME>","ports":{"<HOST_PORT>":"<CONTAINER_PORT>"},"restart":"unless-stopped"}'
isrvd_get "/docker/containers"
```

### 更新容器镜像

```bash
CID=<CONTAINER_ID>  # 从 isrvd_get "/docker/containers" 结果中获取
isrvd_post "/docker/image/pull" '{"image":"<NEW_IMAGE>"}'
isrvd_post "/docker/container/$CID/action" '{"action":"stop"}'
isrvd_post "/docker/container/$CID/action" '{"action":"remove"}'
isrvd_post "/docker/container" '{"image":"<NEW_IMAGE>","name":"<NAME>","ports":{"<HOST_PORT>":"<CONTAINER_PORT>"},"restart":"unless-stopped"}'
```

### Compose 部署

```bash
isrvd_post "/compose/docker" "$(jq -n --arg content "$(cat docker-compose.yml)" '{content:$content}')"
isrvd_post "/compose/swarm" "$(jq -n --arg content "$(cat stack.yml)" '{content:$content}')"
```

### 更新 Compose 服务镜像并重建

```bash
isrvd_put "/compose/docker/<NAME>" '{"serviceName":"<SERVICE_NAME>","image":"<NEW_IMAGE>"}'
isrvd_put "/compose/swarm/<NAME>" '{"serviceName":"<SERVICE_NAME>","image":"<NEW_IMAGE>"}'
```

### 部署 Swarm 服务并验证

```bash
isrvd_post "/swarm/service" '{"name":"<NAME>","image":"<IMAGE>","replicas":<N>,"ports":[{"targetPort":<PORT>,"publishedPort":<PORT>}]}'
isrvd_get "/swarm/services"
```

### 扩缩容

```bash
isrvd_post "/swarm/service/<SVC_ID>/action" '{"action":"scale","replicas":<N>}'
```

### 强制重新部署（滚动更新）

```bash
isrvd_post "/swarm/service/<SVC_ID>/action" '{"action":"force-update"}'
```

### 为新服务配置路由

```bash
# APISIX
isrvd_get "/apisix/routes"
isrvd_post "/apisix/route" '{"name":"<NAME>","uri":"<URI>","status":1,"upstream":{"type":"roundrobin","nodes":{"<HOST>:<PORT>":1}}}'

# APISIX（为已有路由配置/更新 Consumer 访问授权；缺失 Consumer 需先创建并配置 key-auth）
ROUTE_ID=<ROUTE_ID>  # 从 isrvd_get "/apisix/routes" 结果中获取
isrvd_post "/apisix/consumer" '{"username":"<NEW_USERNAME>","plugins":{"key-auth":{"key":"<AUTH_KEY>"}}}'
isrvd_post "/apisix/whitelist" '{"route_id":"'"$ROUTE_ID"'","consumers":["<USERNAME>","<NEW_USERNAME>"],"key_auth":{"header":"token","query":"token","hide_credentials":false}}'

# Caddy（反向代理）
isrvd_post "/caddy/route" '{
  "match": [{"host": ["<DOMAIN>"], "path": ["/*"]}],
  "handle": [{"handler": "reverse_proxy", "upstreams": [{"dial": "<HOST>:<PORT>"}]}]
}'
```

### 临时禁用/启用 APISIX 路由

```bash
isrvd_patch "/apisix/route/<ROUTE_ID>/status" '{"status":0}'
isrvd_patch "/apisix/route/<ROUTE_ID>/status" '{"status":1}'
```

### 更新静态文件（无需重建容器）

直接写 filer，已挂载该目录的容器立即生效：

```bash
# 先查看 filer 可用目录
isrvd_get "/filer/files?path=/"

# 写入小文件
isrvd_put "/filer/file" '{"path":"<FILER_PATH>/<FILE>","content":"..."}'

# 写入大文件：先写到本地再上传（禁止用 base64）
cat > /tmp/<FILE> << 'EOF'
...内容...
EOF
isrvd_upload "/filer/upload" "file" "/tmp/<FILE>" "path=<FILER_PATH>"
```

> filer 路径是 isrvd 内部路径，非宿主机路径。初次创建容器挂载卷时，需先查出宿主机真实路径（见 references/system/filer.md），之后可通过文件接口直接更新文件。

### 其他文件操作

```bash
isrvd_get "/filer/files?path=<DIR>"
isrvd_get "/filer/file?path=<FILE>" '.content'
isrvd_put "/filer/file" '{"path":"<FILE>","content":"<CONTENT>"}'
isrvd_post "/filer/rename" '{"path":"<OLD_PATH>","target":"<NEW_NAME_OR_TARGET_PATH>"}'
isrvd_upload "/filer/upload" "file" "<LOCAL_FILE>" "path=<FILER_DIR>"
```

`/filer/rename` 可用于重命名或移动；`target` 支持相对当前文件所在目录的路径或绝对 filer 路径，目标父目录由后端创建，并由后端校验用户目录边界。
