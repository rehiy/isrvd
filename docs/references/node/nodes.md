# 受管节点 API

> 集中管理的节点接口，仅在 `ISRVD_MODE=center`（中控）下可用，由进程内的网关提供，不由 isrvd 注册 HTTP handler；权限元信息在中控 `GET /account/routes` 中列出，OpenAPI 目录不包含这些网关接口。其他模式下这些路径返回 `404`。
> 能力是否启用可通过 `GET /overview/bootstrap` 响应中的 `probe.node` 判断。
>
> **按路由权限调用**：节点管理检查对应的 `METHOD /api/node/...` 权限，业务转发检查去掉 `/n/<节点ID>` 前缀后的业务路由权限。创始人默认拥有全部权限；权限不足返回 `403`，未登录返回 `401`，中控应用未就绪或正在重载时返回 `502`。
>
> 部署、接入流程与安全边界见 [集中管理](../../multi-node.md)。

---

## 节点管理

### 节点更新

中控「节点管理」的版本列和更新列表复用现有接口。需要 `GET /api/node/nodes`、`GET /api/overview/version` 和至少一种更新方式的权限。目标 Docker 可用时还要有 `GET /api/docker/containers` 权限来识别自身容器。Docker 更新需要 `POST /api/docker/container`，二进制更新需要 `POST /api/overview/upgrade`。中控未启用 Docker 不影响对受管机 Docker 的判断。

通过中控本机或指定受管机的 API 基址查询版本和部署方式。受管机的请求由中控转发到 `/n/<节点ID>/api/` 对应的隧道，鉴权使用相同的规范路由键。

```bash
isrvd_get "/overview/version"
isrvd_get "/overview/bootstrap"
isrvd_get "/docker/containers?all=false"
isrvd_get "/overview/version?current=1"
```

执行步骤与停止条件见[在中控检查和更新节点](../../multi-node.md#在中控检查和更新节点)。二进制和 Docker 的单机更新方式见[升级程序](../overview.md#升级程序)。

### 查询节点列表

```bash
isrvd_get "/node/nodes"
```

返回全部节点，通过 `status` 区分待接入、已激活和已吊销。

**响应字段（节点）：**

| 字段 | 类型 | 说明 |
|------|------|------|
| `id` | string | 节点 ID（只读）：新建节点为 10 位字母数字随机 ID（`0-9A-Za-z`，区分大小写） |
| `name` | string | 节点名称 |
| `status` | string | `pending` 待接入 \| `active` 已激活 \| `revoked` 已吊销 |
| `hostname` | string | 最近一次连接时上报的主机名，首次连接前为空 |
| `os` | string | 最近一次连接时上报的操作系统 |
| `arch` | string | 最近一次连接时上报的 CPU 架构 |
| `createdAt` | string | 节点创建时间（只读） |
| `portmaps` | array | 端口转发规则，未配置时不返回；字段见下文「配置端口转发」 |
| `online` | bool | 当前是否在线 |
| `channels` | object | 在线时返回 `control`、`interactive`、`business` 三个通道的运行状态 |
| `latency` | number | 隧道往返延迟（毫秒），离线为 `0` |
| `agentVersion` | string | 受管机程序版本，离线时不返回 |
| `negotiated` | bool | 是否已成功协商出受管机的能力信息 |
| `features` | string[] | 受管机上报的可选能力（如 `portmap`、`channels-v1`），未协商成功时不返回 |

> 节点令牌仅保存哈希；令牌只在创建节点时返回一次，列表接口不返回。`online`、`channels`、`latency`、`agentVersion`、`negotiated`、`features` 是运行时状态，不持久化。

每个通道包含以下字段。节点在线状态由控制连接决定，数据连接中断不触发节点离线告警。

| 字段 | 含义 |
|---|---|
| `state` | `connecting` 等待连接、`online` 在线、`limited` 并发已满、`disconnected` 已断开、`unsupported` 版本不支持 |
| `checked` | 最近建连、成功探测或断开时间，Unix 毫秒，尚未检查为 0 |
| `active`、`limit` | 活动数、并发上限 |
| `attempts`、`rejected`、`errors` | 当前控制会话内的配额申请、超限拒绝和传输异常次数 |
| `received`、`sent` | 当前 WebSocket 的入站和出站字节数，含复用协议开销 |
| `recoveryMs` | 最近一次重连耗时，毫秒 |

中控可在[告警通知](../system/config.md#应用故障告警)中启用 `notify.events.nodeEnabled`：对已激活节点持续离线约 90–120 秒发送告警，恢复在线后发送一次恢复通知。节点列表接口保持只读，不增加告警记录字段。

### 创建节点并生成 token

```bash
isrvd_post "/node" '{"name":"杭州机房 web-01"}'
```

| 请求字段 | 类型 | 说明 |
|------|------|------|
| `name` | string | 备注，必填；去除首尾空白后须为 1–64 个字符，作为节点名称 |

| 响应字段 | 类型 | 说明 |
|------|------|------|
| `node` | object | 上表中的节点对象，初始 `status` 为 `pending` |
| `token` | string | 86 字符的纯字母数字随机 token，无时效限制，仅在创建时返回 |

中控在 `node-list.yml` 中只保存 token 的 SHA-256 哈希，不保存明文；列表和更新响应均不返回 token，遗失后删除节点并重新创建。

创建后在受管机以 root 身份导出 `ISRVD_MODE=agent`、`ISRVD_CENTER_URL`、`ISRVD_NODE_TOKEN`，再执行安装脚本（系统服务 `bash <(curl -fsSL https://isrvd.rehiy.com/install/) install`，全容器化 `…/install/?script=docker`）。首次认证通过后节点状态变为 `active`，重启和重连继续使用同一 token；环境变量、systemd 与 Docker 部署详见 [集中管理](../../multi-node.md)。

### 重命名节点

```bash
isrvd_put "/node/<ID>" '{"name":"杭州机房 web-01"}'
```

`name` 必填，1–64 个字符。

### 吊销节点

```bash
isrvd_post "/node/<ID>/revoke"
```

令牌立即失效并断开在线连接，之后经隧道的请求返回 `503 节点离线`；该节点的端口转发规则一并清除。已吊销的节点需删除后用新令牌重新接入（受管机被拒绝后每分钟重试，见 [集中管理](../../multi-node.md)）。

### 删除节点

```bash
isrvd_delete "/node/<ID>"
```

删除记录并断开在线连接，原 token 立即失效，同时停止该节点的端口转发监听。待接入节点同样可重命名、吊销或删除；保存失败时保留原记录并返回错误，可重试操作。

### 配置端口转发

在中控监听端口，经隧道转发到节点侧的任意 `host:port`（类似 frp），支持 TCP 与 UDP；也可在 Web 界面「集中管控 → 端口转发」中管理。中控可直接创建规则，部署方式详见 [集中管理](../../multi-node.md)。

```bash
isrvd_put "/node/<ID>/portmap" '{"expected_portmaps":[],"portmaps":[{"name":"SSH","proto":"tcp","bind":"127.0.0.1","listen":20022,"target":"127.0.0.1:22"},{"proto":"udp","bind":"::1","listen":25353,"target":"127.0.0.1:53"}]}'
```

`portmaps` 是完整的目标规则（`[]` 表示清空）。可选的 `expected_portmaps` 是刚从节点列表读取的当前规则（没有规则时为 `[]`），与当前规则不一致时返回 `409`，不会修改监听；请重新读取并确认后再提交。省略 `expected_portmaps` 时按旧接口整体替换，不检查并发更新。保存前先绑定新增端口，保存成功后才开始转发。绑定或保存失败时保留原规则。

| 字段 | 类型 | 说明 |
|------|------|------|
| `name` | string | 备注，可选，最多 64 个字符 |
| `proto` | string | `tcp` 或 `udp` |
| `bind` | string | 中控监听 IPv4 或 IPv6 地址，省略或留空时使用 `127.0.0.1` |
| `listen` | number | 中控监听端口，可选 1–65535，与 `proto`、`bind` 一起标识规则 |
| `target` | string | 节点侧目标 `host:port`；`host` 缺省为 `127.0.0.1`，可为 IP 或主机名；端口 1–65535，整串 ≤200 字符 |

- 每个节点最多 32 条规则；已吊销的节点不能配置；所有节点的 (`proto`, `bind`, `listen`) 组合唯一；`proto` 大小写不敏感。
- 同一地址族的通配 IP 与具体 IP 在协议和端口相同时冲突。中控不会恢复缺少 `bind` 的旧记录；如仍需启用，请重新添加规则。
- 修改监听地址会重新绑定，关闭该规则已有的连接。规则的目标变化时，关闭已有的 TCP 连接和 UDP 会话，保留原监听套接字。修改说明时继续使用已有连接。移除规则、吊销或删除节点时，关闭相应监听和连接。节点离线时关闭已有连接，上线后自动恢复转发。
- 保存非空规则时，在线节点不支持端口转发则返回 `400`；规则写入 `node-list.yml`，中控重启后自动恢复监听，无法绑定的端口会记录告警。
- **转发的连接不经过 isrvd 认证，也不进入审计**，鉴权完全由目标应用负责；该权限等同于访问节点网络内任意地址，请仅授予创始人。到达目标时来源地址均为受管机本机。
- 并发上限：每条 TCP 规则 512 个连接，每条 UDP 规则 256 个来源地址（空闲 60 秒回收）。

---

## 以节点视角访问

`/n/<节点ID>/` 之下的路径等价于直接访问中控，只是业务接口会经隧道转发到该节点。使用脚本时，把 API 根路径换成带节点前缀的地址即可：

```bash
# API_ROOT 形如 https://center.example.com/n/<节点ID>/api
isrvd_login "$API_ROOT" "$USERNAME" "$PASSWORD"
isrvd_get "/docker/containers"
```

| 类别 | 模块 | 处理位置 |
|------|------|----------|
| 经隧道转发到节点 | `overview`、`system`、`filer`、`shell`、`local`、`ssh`、`sftp`、`docker`、`swarm`、`compose`、`cron`、`apisix`、`caddy`、`metrics`、`monitor` | 受管机 |
| 始终由中控处理 | `account`、`copilot`、`node` | 中控 |
| 页面与静态资源 | 其余路径 | 中控 |

- `GET /n/<ID>/api/overview/bootstrap` 的认证信息取自中控。`probe` 中的 `docker`、`swarm`、`compose`、`apisix`、`caddy`、`apisixMonitor`、`caddyMonitor` 取自节点，节点不可达或字段缺失时为 `false`。`node` 和 `copilot` 取自中控。`config` 中的 `title`、`maxUploadSize`、`maxEditSize`、`marketplaceUrl` 取自节点，`links` 与中控合并，其余保持中控。节点返回的值类型不符时忽略。
- 控制或交互文件通道并发已满返回 `429`，交互文件通道不可用返回 `503`。
- 节点不存在返回 `404`；离线或已吊销返回 `503`；隧道故障或受管机拒绝隧道内的本机身份返回 `502`；节点响应超时返回 `504`。中控会话失效仍返回 `401`。
- 节点管理操作、节点上的写操作与 WebSocket 会记入中控的审计页面（`GET /system/audit/logs`），URI 带 `/n/<节点ID>/` 前缀，请求体按 isrvd 的规则脱敏；空成功响应记为 `200`，WebSocket 升级成功记为 `101`；受管机本机的审计页面里同一操作记录为其本地创始人。

### `?token=` 的适用范围

与 isrvd 原生规则一致：只有 WebSocket 升级请求，以及 isrvd 声明了 `QueryToken` 的 `GET` 路由（如文件下载、容器文件下载、Docker 容器和 Swarm 服务的 `/logs`）可以用 `?token=` 认证。日志路由的 JSON 快照与 SSE 共用此认证规则及同一路由权限。**其余请求包括所有写操作与节点管理接口，必须使用 `Authorization` 头**，否则返回 `401`。这样可避免令牌进入访问日志、浏览器历史和 `Referer`。

---

## 受管机接入接口

以下接口由受管机自动调用，不需要手工操作；这里列出便于排查与对接。路径相对 API 根（`/api`），不要求登录，由节点令牌与按来源 IP 限流保护。

### 建立隧道

`GET /node/connect` 是 WebSocket 升级请求，无法用 `isrvd_*` 调用。令牌只经 `Authorization: Bearer <token>` 头传递，中控按完整 token 的 SHA-256 哈希查找节点，待接入节点首次认证通过时更新为 `active`。

三条独立 WebSocket 连接共用 `GET /node/connect`。没有通道类型与会话标识请求头时建立控制连接；数据连接沿用上述认证，另需 `X-Isrvd-Channel`（`interactive` 或 `business`）和 `X-Isrvd-Generation`（当前控制会话标识）。数据连接不能激活节点。控制连接断开时两条数据连接一同关闭。

| 状态码 | 场景 |
|---|---|
| 403 | 令牌无效、不存在、已吊销，服务已关闭，请求带 `Origin`，或数据通道类型、控制会话标识无效 |
| 409 | 同一 token 的同类通道已在线或握手中（不断开旧连接；升级失败会释放握手占用，断线后可再次连接） |
| 429 | 认证失败超限（按连接对端 IP 限流，10 次/分钟，忽略 `X-Forwarded-For` 等转发头；同一反向代理后的客户端共享额度） |

受管机收到 401/403 时每分钟重试，其余状态码走指数退避重连。

### 协商接口

`GET /agent/info` 只在隧道内可达（不经 `/api/`），中控连接后调用。响应 `{success, payload:{mode, version, hostname, os, arch, features}}`。支持 `channels-v1` 时，中控登记控制连接后再次调用同一接口，携带 `X-Isrvd-Generation` 会话标识；受管机确认并启动两条数据连接，返回 `204`。未协商出该能力时只保留常规管理和升级，交互文件请求返回 503，业务转发不可用。
