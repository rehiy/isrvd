# 监控指标 API

模块名：`metrics`。始终可用；未配置 Caddy / APISIX Admin 地址时，对应出口返回 404。所有路由需在成员 `permissions` 中逐条授予对应的 `METHOD /api/metrics...` 权限（创始人除外）。

- **指标出口**：`/api/metrics/apisix`、`/api/metrics/caddy` 每次请求直接抓取并原样返回网关指标，不解析、差分、聚合或保存历史；`/api/metrics/host`、`/api/metrics/containers` 导出最后保存的监控记录，不重新采集。各出口独立授权。
- **范围**：本机与容器的指标出口读取后台保存的记录，监控历史和 Swarm 资源统计也使用这些样本。`/api/monitor/host?since=0`、`/api/monitor/container?since=0&id=<CONTAINER_ID>` 和 `/api/docker/container/:id/stats` 仍提供实时采集。
- **开关**：本机与容器出口默认启用，持久化在 `metrics` 配置分区，仅通过系统配置修改（保存后生效）；禁用只阻止对应出口读取，不影响其他监控、监控日志或告警。Caddy / APISIX 的指标开关是网关自身状态，经 Admin API 由 `PUT /api/caddy/metrics`、`PUT /api/apisix/metrics` 修改（立即生效）。
- **页面**：系统配置 → 监控指标（`/system/config/metrics`）统一管理监控采集间隔与指标出口，两者互不联动；告警规则与 Webhook 通道位于「告警通知」。内置概览通过独立 `/api/monitor/apisix`、`/api/monitor/caddy` 查询结构化采样与短期历史（见 [overview.md](overview.md#网关监控monitor-模块)），不请求指标原文出口；长周期分析由外部监控系统处理。

## 抓取地址

| 网关 | 默认地址 | 说明 |
|------|----------|------|
| Caddy | `<caddy.adminUrl>/metrics` | Caddy Admin 端点 |
| APISIX | `<apisix.adminUrl 的 scheme://host>:9091/apisix/prometheus/metrics` | 可用 `apisix.metricsUrl` 覆盖 |

抓取地址只来自配置，不接受请求参数；抓取不跟随重定向。`apisix.metricsUrl` 含用户信息、查询参数、片段或无法解析时，系统配置查询将整个地址替换为 `******`，保存时回传该占位符保留原地址及凭据；提交完整新地址替换原值，提交空字符串恢复默认地址。配置保存的审计日志始终隐藏 `metricsUrl`。

## 开启指标做了什么

- **Caddy**：为全部 HTTP server 设置 `metrics`。优先写入 `{"per_host": true}`（原始指标带 `host` 标签，供外部监控使用）；仅当配置加载返回 HTTP 400 且明确不识别 `per_host` 字段时回退为 `{}`，兼容 Admin API 的 JSON 错误响应及纯文本响应（包括默认镜像使用的 Caddy 2.8.4），关闭后可再次开启；其他错误直接返回。已存在 `metrics` 的 server 保持不变。关闭时移除。镜像 `docker-caddy` 的默认配置已预置 `"metrics": {}`。
- **APISIX**：在 ID 为 `isrvd-metrics` 的 Global Rule 中启用 `prometheus` 插件（新建时 `prefer_name: true`），保留其他插件。已有规则实际启用了该插件时不重复创建；`_meta.disable: true` 不视为启用，自管规则重新开启时只移除禁用标志，保留原插件参数及其他元数据。关闭时只移除自管规则中的指标插件，规则为空才删除；若其他规则也实际开启了指标，返回 409，需在 APISIX 中关闭，不修改用户规则。

## 原始指标口径

APISIX 与 Caddy 的指标名、标签、单位及计数语义由网关自身定义。`metrics` 出口不转换单位、不求和、不去重，也不将累计计数解释为 QPS 或时间窗口内的请求量。原始文本仅通过各自指标出口提供，不在内置页面预览。独立 `monitor` 模块在后台解析白名单指标、计算区间统计并保存短期历史，不改变出口原文。

---

## 路由列表

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/metrics/apisix` | APISIX 指标原样透传，指标文本格式（`text/plain; version=0.0.4`，不是统一 JSON 响应） |
| GET | `/api/metrics/caddy` | Caddy 指标原样透传，指标文本格式 |
| GET | `/api/metrics/host` | 最后保存的主机监控指标，指标文本格式；禁用或存储未就绪返回 503 |
| GET | `/api/metrics/containers` | 各容器最后保存的资源指标，指标文本格式；禁用或存储未就绪返回 503 |
| GET | `/api/metrics/status` | 本机、容器及已配置网关的指标状态 |
| PUT | `/api/caddy/metrics`、`/api/apisix/metrics` | 开启或关闭对应网关的指标，属于网关模块；`/api/metrics/*` 仅用于读取 |

---

## 接口详情

### 指标抓取

使用「API Token」以 Bearer 方式认证（创建方式见 [account.md](system/account.md)）。令牌所属成员需被授予对应路由的权限，例如只授予 `GET /api/metrics/host` 即只能抓取本机监控。

```bash
isrvd_get "/metrics/apisix" --raw
isrvd_get "/metrics/caddy" --raw
isrvd_get "/metrics/host" --raw
isrvd_get "/metrics/containers" --raw
```

抓取配置示例（`scrape_configs` 语法）：

```yaml
scrape_configs:
  - job_name: isrvd-caddy
    metrics_path: /api/metrics/caddy
    authorization: { credentials: <API Token> }
    static_configs: [{ targets: ["isrvd.example.com:8080"] }]
```

`apisix`、`host`、`containers` 同理，分别配置为独立 job。网关未配置返回 404，抓取失败返回 502（抓取端记为目标不可用）。

本机和容器出口未配置开关时默认启用。禁用时在读取记录前返回 503 和统一 JSON 错误 `指标出口已禁用`，不输出指标文本；开关只控制出口读取，不影响后台采集、历史保存或告警。开关与成员抓取权限相互独立。

`/api/metrics/host` 每次请求直接读取最后保存的主机记录，不重新采集。记录的新鲜度由 `monitor.interval` 和最近一次成功写入决定；后台采集关闭时仅能读取既有记录。尚无保存记录时返回 200 和空文本，存储未就绪返回 503，读取或解析失败返回 502。其余指标均为该记录中的采样值，`isrvd_host_cpu_usage_percent` 为各逻辑核使用率的算术平均，反映采集时刻而非区间平均。出口不输出逐样本时间戳，抓取端可用 `time() - isrvd_host_last_collect_timestamp_seconds` 判断数据是否过期。输出指标（`_total` 为 counter，其余为 gauge）：

| 指标 | 标签 |
|------|------|
| `isrvd_host_uptime_seconds`、`isrvd_host_cpu_usage_percent` | |
| `isrvd_host_last_collect_timestamp_seconds` | 最后保存记录的采集时间（Unix 秒） |
| `isrvd_host_memory_total_bytes`、`isrvd_host_memory_used_bytes` | |
| `isrvd_host_swap_total_bytes`、`isrvd_host_swap_used_bytes` | |
| `isrvd_host_filesystem_size_bytes`、`isrvd_host_filesystem_used_bytes` | `device` `mountpoint` `fstype` |
| `isrvd_host_network_receive_bytes_total`、`isrvd_host_network_transmit_bytes_total` | `interface` |
| `isrvd_host_disk_read_bytes_total`、`isrvd_host_disk_written_bytes_total` | `device` |
| `isrvd_host_gpu_utilization_percent`、`_memory_used_bytes`、`_memory_total_bytes`、`_temperature_celsius` | `gpu` `name`（无 GPU 时不输出） |
| `isrvd_go_goroutines`、`isrvd_go_memory_alloc_bytes`（堆已分配字节） | isrvd 进程自身，不属于主机 |

`/api/metrics/containers` 从保留文件读取各容器最后一条记录，不请求 Docker Stats / Top；首次抓取从有效窗口所在的日期文件恢复记录，之后只读取新增行；禁用采集时有效窗口为保留期。无记录返回 200 和空文本，存储未就绪返回 503，读取失败返回 502。超过 `max(3 × monitor.interval, 60)` 秒未更新的记录不输出；样本以 `name` 和完整 `id` 标识，不含 `image` 标签：

| 指标 | 标签 | 说明 |
|------|------|------|
| `isrvd_container_info` | `name` `id` | 容器信息，值恒为 1 |
| `isrvd_container_last_collect_timestamp_seconds` | `name` `id` | 该容器最后保存记录的采集时间（Unix 秒） |
| `isrvd_container_cpu_usage_seconds_total` | `name` `id` | 累计 CPU 时间（秒），用 `rate()` 得到使用率 |
| `isrvd_container_memory_usage_bytes` | `name` `id` | 内存工作集（cgroup v1 扣除 `total_inactive_file`，v2 扣除 `inactive_file`；不扣除全部 `cache`） |
| `isrvd_container_memory_limit_bytes` | `name` `id` | 内存上限；未设置上限时 Docker 返回宿主机内存总量 |
| `isrvd_container_network_receive_bytes_total`、`isrvd_container_network_transmit_bytes_total` | `name` `id` | 全部网卡累计收发字节 |
| `isrvd_container_disk_read_bytes_total`、`isrvd_container_disk_written_bytes_total` | `name` `id` | 块设备累计读写字节 |
| `isrvd_container_pids` | `name` `id` | 容器内进程数 |

### 查询指标状态

**GET** `/api/metrics/status`

```bash
isrvd_get "/metrics/status"
```

并行检查 Caddy 和 APISIX 的管理开关与抓取端点，所有检查共用 5 秒超时。单项超时记录在对应来源的状态里，仍返回其他来源的结果。

响应 `payload`：

```json
[
  { "name": "host", "configured": true, "available": true, "enabled": true, "scrapable": true, "url": "/api/metrics/host", "collection": { "state": "ready", "storageState": "ready", "lastAttemptAt": 1780000000, "lastSuccessAt": 1780000000, "lastSavedAt": 1780000000, "stale": false } },
  { "name": "containers", "configured": true, "available": false, "enabled": false, "scrapable": false, "url": "/api/metrics/containers", "collection": { "state": "unavailable", "storageState": "waiting", "lastAttemptAt": 0, "lastSuccessAt": 0, "lastSavedAt": 0, "stale": false } },
  { "name": "caddy", "configured": true, "available": true, "enabled": true, "scrapable": true, "url": "/api/metrics/caddy" },
  { "name": "apisix", "configured": false, "available": false, "enabled": false, "scrapable": false, "url": "/api/metrics/apisix" }
]
```

| 字段 | 类型 | 说明 |
|------|------|------|
| `name` | string | 来源标识，固定按 `host`、`containers`、`caddy`、`apisix` 顺序返回四项 |
| `configured` | boolean | 是否已配置抓取地址；本机和容器始终为 true，未配置 Admin 地址的网关为 false（其余字段均为 false，不执行抓取检查） |
| `available` | boolean | 本机始终为 true；容器表示 Docker 是否就绪（不影响保存开关）；网关表示管理服务是否可用（未配置时为 false） |
| `enabled` | boolean | 对应来源是否已开启指标，与采集能力独立；`enabledUnknown` 为 true 时不能据此判断关闭 |
| `enabledUnknown` | boolean? | 仅网关开关查询失败时返回 true；本机、容器、管理服务不可用或仅抓取失败时不返回 |
| `scrapable` | boolean | 本机和容器由 enabled 与 available 推导，不执行采集，不保证实际采集成功；网关实际检查抓取结果 |
| `url` | string | 所有来源均为 isrvd API 出口路径，不返回上游地址、URL 用户信息或查询凭据；节点和子路径部署需按当前 API 根路径生成出口地址 |
| `error` | string? | 按请求语言翻译的最近一次检查失败原因；管理接口失败仅返回通用提示，不泄露上游响应或凭据 |
| `collection` | object? | 本机和容器的后台采集与历史存储状态；网关省略 |

`collection` 仅报告当前采集器的运行状态。查询不会触发采集或读取历史；应用启动或配置重载前写入的记录仍可查询，时间戳不会回填到此状态。

| 字段 | 类型 | 说明 |
|------|------|------|
| `state` | string | `disabled` 采集禁用，`unavailable` 采集器未就绪，`waiting` 首轮未完成，`ready` 最近一轮采样成功，`partial` 部分容器采样成功，`no_data` 当前没有容器，`failed` 最近一轮未取得样本或无法列出容器 |
| `storageState` | string | `waiting` 尚未读写，`ready` 最近读写正常，`failed` 最近读写有失败。写入故障不改变采样状态 |
| `lastAttemptAt` | integer | 最近一轮采集结束时间，Unix 秒，未完成为 0 |
| `lastSuccessAt` | integer | 最近取得的样本时间，Unix 秒，未采到为 0 |
| `lastSavedAt` | integer | 最近成功写入的样本时间，Unix 秒，未保存为 0 |
| `stale` | boolean | 采集启用且本次运行已有保存记录时，最近保存样本超过 `max(3 × monitor.interval, 60)` 秒或其时间超前 |

监控指标页面分别展示指标出口、采样与存储状态。配置权限或接口状态读取权限可使容器卡片在 Docker 不可用时仍显示。

页面在 bootstrap 完成后、手动刷新、系统配置保存/重载和网关操作后查询状态，不轮询，需 `GET /api/metrics/status` 权限；无此权限时不请求。状态查询失败或开关状态未知时禁止网关开关操作，手动刷新可重试。本机/容器开关以系统配置草稿为准，不依赖状态读取权限；仅有指标权限的用户可操作网关开关，无需系统配置权限。开启本机/容器出口不会自动开启采集，也不保证记录持续更新；外部监控抓取须分别授予各出口权限。

### 开启或关闭网关指标

**PUT** `/api/caddy/metrics`、**PUT** `/api/apisix/metrics`

```bash
isrvd_put "/caddy/metrics" '{"enabled":true}'
isrvd_put "/apisix/metrics" '{"enabled":false}'
```

| 字段 | 类型 | 说明 |
|------|------|------|
| `enabled` | boolean | `true` 开启，`false` 关闭（必填） |

网关指标开关属于网关自身状态，由各网关模块的路由修改，使用该模块的权限与可用性判断；`/api/metrics/*` 只负责读取（抓取出口与状态）。`enabled` 缺失或为 null 返回 400。本机与容器出口开关不经这两个接口，只能通过 `PUT /api/system/config` 的 `metrics` 分区修改，保存后随配置发布生效，需系统配置写权限。

对应网关服务不可用返回 503（与该模块其他接口一致），网关 Admin API 调用失败返回 502。关闭 APISIX 指标时若其他全局规则仍启用该插件，返回 409，不修改任何规则。
