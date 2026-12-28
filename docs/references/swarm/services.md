# Swarm 服务 API

创建服务、扩缩容和强制更新总是启用 registry 查询以解析镜像 tag/digest；仅当服务镜像的 registry host 匹配 `docker.registries[].url` 且该仓库配置了用户名和密码时，才会以 Swarm 原生 registry auth 方式附带认证，便于 Worker 节点拉取私有仓库镜像。Docker Hub 镜像（含 `library/nginx` 这类无 host 形式）不匹配认证。

> Swarm Manager 不可用时，服务管理路由返回 `503`；请求体绑定失败返回 `400`，其余错误（含 `name`、`image` 缺失）返回 `500`。

## 查询服务资源

```bash
isrvd_get "/monitor/swarm?since=0"
isrvd_get "/monitor/swarm?since=300"
```

需要 `GET /api/monitor/swarm` 权限。接口查询当前 Docker 引擎，可用于 Manager 或 Worker。`since` 可取 `0`（默认，仅最新值）、`300`、`3600`、`21600`。监控复用已保存的容器统计。

`payload.nodeID` 是 Docker Swarm 节点 ID，未加入 Swarm 时为空。`payload.services[]` 每项含 `id`（Swarm 服务 ID）、`latest`（最新聚合）和 `history`（历史聚合，空时为 `[]`）。

| 采样字段 | 含义 |
|---|---|
| `ts` | Unix 秒。历史为对齐到 Unix 时间的桶起点，桶宽为 `max(60, ceil(since / 120))` 秒。最新值取参与聚合的样本中最晚的时间。 |
| `cpuCores` | 副本 CPU 实际占用的逻辑核数之和。 |
| `memoryBytes` | 副本内存工作集字节数之和。 |
| `cpuSamples` / `memorySamples` | 进入对应合计的副本数。计数为零表示无样本。 |
| `cpuTasks` / `memoryTasks` | 各指标参与合计的 Swarm 任务 ID 列表，无样本时省略。 |

最新值仅汇总当前运行副本，并且只读取最近 `max(3 × 采集间隔, 60)` 秒的样本，禁用采集时不提供最新值。历史按采样时记录的服务与任务身份汇总，每个任务在每桶中取最新记录。旧记录可通过仍保留的容器标签补齐身份，容器已删除且旧采样没有保存身份时无法归属。采集器不可用时返回 `503`，历史文件读取失败时返回 `500`。

## 列出服务

```bash
isrvd_get "/swarm/services"
```

| 字段 | 类型 | 说明 |
|------|------|------|
| id | string | 服务 ID |
| name | string | 服务名 |
| image | string | 镜像 |
| mode | string | `replicated` / `global` |
| replicas | number \| null | 副本数；global 模式为 `null` |
| runningTasks | number | 运行中的任务数 |
| networks | string[] | 接入的网络名称列表，未配置时省略 |
| ports | object[] \| null | `{protocol, targetPort, publishedPort, publishMode}`；无端口时为 `null` |
| createdAt | string | 创建时间（RFC3339） |
| updatedAt | string | 更新时间（RFC3339） |

## 查看服务详情

```bash
isrvd_get "/swarm/service/<SVC_ID>"
```

返回完整 `ServiceDetail`，在列表字段基础上额外包含：`env、args、mounts、labels、constraints`。

## 创建服务

```bash
isrvd_post "/swarm/service" '{
  "name": "<NAME>",
  "image": "<IMAGE>",
  "replicas": <N>,
  "ports": [{"targetPort": <PORT>, "publishedPort": <PORT>, "protocol": "tcp"}],
  "mounts": [{"type": "bind", "source": "<HOST_PATH>", "target": "<CONTAINER_PATH>"}],
  "constraints": ["node.hostname == <NODE_HOSTNAME>"]
}'
```

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| name | string | ✅ | 非空服务名，不接受纯空白 |
| image | string | ✅ | 镜像 |
| mode | string | | `replicated`（默认）/ `global`；非 `global` 的值一律按 `replicated` |
| replicas | number | | 副本数；不传或传 `0` 均按 `1`（创建时不能建 0 副本服务） |
| env | string[] | | 环境变量 |
| args | string[] | | 命令参数 |
| networks | string[] | | 网络名 |
| ports | object[] | | `{targetPort, publishedPort, protocol, publishMode}`；`protocol`：`tcp`（默认）/`udp`，`publishMode`：`ingress`（默认）/`host`，其他值按默认处理 |
| mounts | object[] | | `{type, source, target, readOnly}`；`type`：`bind`（默认）/`volume`，其他值按 `bind` |
| labels | object | | 标签 |
| constraints | string[] | | 放置约束；指定运行节点时使用 `node.hostname == <NODE_HOSTNAME>` |

返回 `{"id": "<SVC_ID>"}`。

## 服务操作

`action` 仅支持 `scale` / `remove` / `force-update`，其他值返回"不支持的操作"。

## 扩缩容

```bash
isrvd_post "/swarm/service/<SVC_ID>/action" '{"action":"scale","replicas":<N>}'
```

说明：`replicas` 必填（非负整数，可为 `0`），缺失时返回"不支持的操作: scale"；仅 replicated 模式服务支持扩缩容。

## 删除服务

```bash
isrvd_post "/swarm/service/<SVC_ID>/action" '{"action":"remove"}'
```

## 强制更新（重新部署）

```bash
isrvd_post "/swarm/service/<SVC_ID>/action" '{"action":"force-update"}'
```

## 服务日志

日志快照和实时日志共用 `GET /api/swarm/service/:id/logs` 权限，无需服务详情权限。Web 控制台打开日志页时自动连接实时日志；可点击「停止」断开后再点击「连接」。连接期间更改行数会重新连接并清空当前输出；断开后更改只在下次连接时生效。上翻查看历史时暂停自动滚动，回到底部附近后随新日志继续滚动。日志超过面板缓冲上限时，仅保留最新内容并显示截断提示；停止连接后提示仍保留，重新连接时与旧日志一起清除。

### JSON 快照（默认）

```bash
isrvd_get "/swarm/service/<SVC_ID>/logs?tail=100"
```

返回的 `payload.logs` 是日志文本块数组（无日志时为 `null`），按顺序拼接即可还原文本，不要额外插入换行。快照最多保留 4 MiB 日志正文，超出后追加 `[output truncated at 4194304 bytes]`。

两种模式的 `tail` 均默认 `100`，可传 `all`；日志记录带时间戳。

### SSE 实时日志

仅当 `Accept` 只有一个值，且该值为不带参数的 `text/event-stream` 时返回 SSE；省略、使用通配符或同时列出其他媒体类型时均返回 JSON。响应带有 `Vary: Accept`。

```bash
curl --no-buffer -H 'Accept: text/event-stream' -H "Authorization: Bearer $TOKEN" \
  "$API_ROOT/swarm/service/<SVC_ID>/logs?tail=100"
```

`API_ROOT` 包含 `/api`。浏览器原生 `EventSource` 会自动发送 SSE 请求头，可使用 `?token=` 认证；JSON 快照也接受该查询参数。

连接建立后先回放请求的历史日志，再持续推送服务各任务的聚合日志。普通 `message` 事件的 `data` 是 JSON 字符串（不是按行分帧）；解码后直接按顺序拼接。连接期间每 25 秒发送 `heartbeat`（`data: ping`）；正常结束发送 `end`（`data: done`），启动或读取日志流失败（包括 Docker 日志帧不完整）时发送 `error`，不发送 `end`；`error` 的 `data` 为错误文本。客户端断开连接即可停止接收。
