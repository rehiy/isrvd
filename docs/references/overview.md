# Overview（概览与监控）API

## 启动聚合（Bootstrap）

```bash
isrvd_get "/overview/bootstrap"
```

前端启动专用接口，**无需登录即可调用**（`AccessAnon`）。始终返回 `auth`；登录后另含 `probe`、`config`。

| 字段 | 类型 | 说明 |
|------|------|------|
| `auth` | object | 当前认证信息（`mode`（`jwt` / `header`）、`username`、`member`、`oidcEnabled`、`oidcBtnLabel`、`passkeyEnabled`、`passwordDisabled`、`passwordMinLength`）；未登录时省略 `username`/`member`；代理 Header 模式下 `oidcEnabled`、`passwordDisabled` 恒为 `false` |
| `probe` | object | 服务可用性，仅已登录时返回：`copilot`、`apisix`、`caddy`、`docker`、`swarm`、`compose`、`node`；各项并发探活，整体 5 秒超时；`copilot` 需 `copilot.baseUrl` 与 `apiKey` 均已配置才为 `true`；`node` 仅在 `center` 模式注册，表示多节点管理可用 |
| `config` | object | 前端启动所需的最小配置，仅已登录时返回：`title`、`maxUploadSize`、`maxEditSize`（在线编辑文件大小上限，字节）、`marketplaceUrl`、`openapiEnabled`、`links` |

`probe.apisixMonitor` 和 `probe.caddyMonitor` 分别表示当前节点是否配置了对应网关的指标来源。它们独立于管理 API 探活和采集间隔，缺失时视为 `false`。

`config.title` 为系统配置中的浏览器标题，留空时前端使用 `iSrvd`；节点视角下 `title` 取自节点，`links` 为中控与节点的合并（中控在前、按 `url` 去重，仅保留 `http(s)` 链接）。

---

## 版本信息

```bash
isrvd_get "/overview/version"
```

获取当前版本及最新版本信息，需要 `GET /api/overview/version` 路由权限（`AccessPerm`，创始人不受限）。检查由目标机器发起，不需要 GitHub 或 CNB 账户。

1. 中国大陆优先查询 [CNB](https://cnb.cool/rehiy/isrvd/-/releases/latest)，其他地区或国家代码探测失败时优先查询 [GitHub](https://github.com/rehiy/isrvd/releases/latest)。用 `HEAD` 读取公开发布页跳转到的稳定版标签 `vX.Y.Z`，按数字逐段比较。版本相同即结束检查。
2. 发现更高版本时，先确认该标签下存在本机平台的 `isrvd-<os>-<arch>.tar.gz`。请求失败、跳转或标签异常、版本落后于本机、附件不可用时改查另一平台。两个平台都不可用时再请求原升级服务 `https://isrvd.rehiy.com/update/`。每个来源最多等待 6 秒。
3. 成功结果缓存 5 分钟。全部来源失败时不使用过期的下载地址，节点更新页显示「检查失败」。可在目标机器的服务日志中查找 `version check failed`。

升级轮询仅读取当前运行版本，不触发远端版本检查或镜像源探测。响应结构不变，其他字段返回零值。

```bash
isrvd_get "/overview/version?current=1"
```

| 字段 | 类型 | 说明 |
|------|------|------|
| `current` | string | 当前运行版本 |
| `latest` | string | 远端最新版本（5 分钟缓存） |
| `release` | string | 本次采用的发布页 URL，无地址时省略 |
| `hasUpdate` | boolean | 版本高于本机且有可用安装包时为 `true` |
| `updaterImage` | string | 推荐的 docker-updater 镜像，按国家代码自动选择（6 小时缓存）：探测到 `country_code=CN` 时返回 `docker.cnb.cool/rehiy/docker-updater:latest`，否则返回 `rehiy/docker-updater:latest`。探测失败时回退为默认镜像 |

---

## 监控数据（monitor 模块）

资源概览页面使用独立 `monitor` 接口；`overview` API 只负责启动信息、版本和升级，不再承载监控数据或使用 `type` 参数分发。管理台的启动聚合、概览主机监控和仅查询当前版本的请求最多等待 10 秒；完整版本检查最多等待 35 秒。跨节点主机采样保留 5 秒预算。

```bash
# 主机监控（实时模式）
isrvd_get "/monitor/host?since=0"

# 主机监控（历史数据）
isrvd_get "/monitor/host?since=3600"   # 最近1小时
isrvd_get "/monitor/host?since=21600"  # 最近6小时
isrvd_get "/monitor/host?since=43200"  # 最近12小时
isrvd_get "/monitor/host?since=86400"  # 最近24小时

# 容器监控
isrvd_get "/monitor/container?since=3600&id=<CONTAINER_ID>"
isrvd_get "/monitor/container?since=0&id=<CONTAINER_ID>"

# 批量读取容器后台最新样本
isrvd_get "/monitor/containers"
```

主机与单容器查询分别需要 `GET /api/monitor/host`、`GET /api/monitor/container` 权限；两者独立，与网关监控和指标出口权限互不替代。前端 `/local/monitor` 入口按主机监控权限显示。

不自动迁移成员授权，新监控权限需按需手动配置。旧接口已移除，中控与受管节点应同步升级。

**主机与单容器查询参数：**

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `since` | number | | 时间范围（秒），默认 `3600`：`0`=实时模式，其他任意正整数为历史窗口（常用 `3600`/`21600`/`43200`/`86400`）；非法、负数或溢出按 `3600` 处理 |
| `id` | string | 单容器必填 | `/monitor/container` 缺失 ID 返回 400，接受完整 ID 或唯一短 ID；主机查询不使用此参数 |
| `name` | string | | 仅容器历史查询可选；先核对当前 ID 与名称一致，再查询同节点同名容器重建前后的原始记录。不传时仍按实例 ID 查询，`since=0` 行为不变 |

批量路由 `/monitor/containers` 同时需要 `GET /api/monitor/containers` 和 `GET /api/docker/containers` 权限，无查询参数。它只读取同一引擎已保存的有效样本，不调用 Docker 或触发采集。响应 `payload` 包含：

| 字段 | 类型 | 说明 |
|------|------|------|
| enabled | boolean | 后台采集是否启用；禁用时返回空样本 |
| ts | number | 服务端查询时间（Unix 秒） |
| maxAgeSeconds | number | 样本有效期，启用时为 `max(3 × monitor.interval, 60)` 秒；禁用时为 0 |
| samples | array | 有效样本，无记录返回空数组 |
| samples[].id、samples[].ts | string、number | 完整容器 ID、采样时间（Unix 秒） |
| samples[].cpuPercent、samples[].cpuCores | number? | 所用 CPU 核数 × 100、Docker 引擎逻辑核数。缺指标时省略 |
| samples[].memoryUsage、samples[].memoryLimit | number? | 内存工作集与容器内存上限（字节）。缺指标时省略 |

**单条记录格式：**

控制台的系统监控与容器统计页并行读取历史和实时数据。切换主机时间范围时，旧图保留到新数据返回。容器统计以实时数据为准，迟到的历史会补齐曲线和速率基线。

历史查询（`since>0`）返回记录数组，服务端在最近 3 个自然日的保留范围内读取并按有效时间窗口降采样，返回点数控制在约 **300** 个以内。请求取消会中止扫描。实时模式（`since=0`）返回单条记录且不写入文件；实时查询容器时 Docker 不可用或采集失败，响应省略 `payload` 字段。采集间隔未配置（`monitor.interval` 禁用）时历史查询只返回已有数据，实时模式不受影响。历史文件读取失败返回 500。

主机、Docker 容器、APISIX 和 Caddy 各自按配置间隔采集。Docker 后台列举和单个容器采样请求各有 5 秒超时，最多同时采样 4 个容器，成功的样本各自写入，失败的样本跳过。四类历史均按本地自然日写入 `server.rootDirectory/monitor/` 下原有的 `host`、`ctr`、`apisix`、`caddy` 文件。写入由各来源的采集任务完成，失败后至少间隔 30 秒重试。读取历史可与同一来源的写入并行，只读取已写完的记录。各日期文件首次扫描时按需建立内存时间偏移索引，后续短窗口查询可跳过早于窗口的数据。重启或文件替换后索引会重建，历史文件及保留规则不变。

| 字段 | 类型 | 说明 |
|------|------|------|
| ts | number | 采集时间戳（Unix 秒） |
| data | object | host 为 `HostStat`；container 为 Docker 原生 `container.StatsResponse`（`/containers/<id>/stats` 原始结构） |
| container_id | string | 仅容器历史记录返回 |
| swarm | object? | Swarm 历史采样包含 `serviceID`、`taskID`、`nodeID`，用于在任务更新或容器删除后关联服务 |

**`HostStat`（host 的 `data`）：**

| 字段 | 类型 | 说明 |
|------|------|------|
| system | object | 系统资源明细：`hostId`、`hostName`、`os`、`platform`、`kernelArch`、`createAt`、`uptime`、`cpuCore`、`cpuCoreLogic`、`cpu`、`cpuPercent[]`、`memoryTotal`、`memoryUsed`、`swapTotal`、`swapUsed`、`diskTotal`、`diskUsed`、`diskReadBytes`、`diskWriteBytes`、`diskPartition[]{device, mountpoint, fstype, total, used}`、`netBytesRecv`、`netBytesSent`、`netInterface[]{name, bytesRecv, bytesSent, dropin, dropout, ipv4List, ipv6List}`、`publicIpv4`、`publicIpv6` 等（字节单位；分区与汇总值已过滤虚拟挂载） |
| time | string | 系统当前本地时间，格式 `YYYY-MM-DD HH:mm:ss` |
| timezone | string | 系统当前时区，包含 UTC 偏移，如 `CST UTC+08:00` 或 `UTC+00:00` |
| diskIO | object[] | `{name, readBytes, writeBytes, readCount, writeCount}`（累计值） |
| gpu | object[] \| null | `{index, deviceKey, name, vendor, memoryUsed, memoryTotal, utilization, temperature, powerUsage, fanSpeed}`；无 GPU 时为 `null` |
| go | object | Go 运行态：`version`、`numCPU`、`numGoroutine` 及内存统计 |

**`system.cpu`（CPU 静态信息，必填）：**

| 字段 | 类型 | 说明 |
|------|------|------|
| models | string[] | 非空型号去重列表；不表示 CPU 封装数 |
| packages | number \| null | 系统报告的逻辑处理器所涉及的封装数；不含空插槽和完全不可见的离线封装，逐逻辑处理器数据完整且封装 ID 均可确认时才返回数量 |
| physicalCores | number \| null | 系统报告的物理核心总数；无法确认时为 `null` |
| logicalCPUs | number \| null | 系统报告的逻辑处理器总数；无法获取时为 `null` |
| processors | object[] | 按逻辑处理器 `id` 排序，每项 `{id, packageId, coreId, model, vendor}`；未知 `packageId` / `coreId` 为 `null`，字符串 `"0"` 有效 |

`processors` 的每项是一个逻辑处理器，不是物理 CPU 或物理核心；物理核心按 `(packageId, coreId)` 识别，任一 ID 未知时不能推断。相同封装可包含多个型号，多个封装也可使用相同型号。当前依赖仅在 Linux 提供可确认的逐逻辑处理器信息，其他平台返回空 `processors`、未知 `packages`，保留型号及可确认的汇总数量；物理核数仅采用 Linux、Windows、macOS 的平台采集结果。未知数量不是 0，`processors.length` 也不保证等于逻辑处理器总数。

型号与拓扑统一使用 `cpu`，页面直接展示 `cpu.models`。`cpuCore`、`cpuCoreLogic` 和聚合 `cpuPercent[]` 仍用于概要及使用率统计。独立计数小于已识别的处理器或物理核心数，以及物理核心数大于逻辑数时，相应 `cpu` 数量字段置为 `null`；已识别型号和处理器记录保留。

---

## 网关监控（monitor 模块）

```bash
# 最新后台采样：只读缓存，不直接抓取上游
isrvd_get "/monitor/apisix?since=0"
isrvd_get "/monitor/caddy?since=0"

# 最近一小时的区间采样历史
isrvd_get "/monitor/apisix?since=3600"
isrvd_get "/monitor/caddy?since=3600"
```

分别需要 `GET /api/monitor/apisix`、`GET /api/monitor/caddy` 权限，与网关管理、`overview` 和原始 `metrics` 出口权限互不替代。管理 API 不可用时仍可查询已保存历史；中控节点视角由原有 `/n/<节点ID>/api/...` 转发规则处理。

Swarm 服务的本地采样和历史同样通过监控路由 `/monitor/swarm` 查询，支持 Manager 和 Worker。详见 [Swarm 服务资源](swarm/services.md#查询服务资源)。

`since` 为非负整数秒数，默认 `0`；非法、负数、溢出返回 `400`。`0` 返回最新缓存且 `records=[]`；正数返回历史和最新缓存，最多约 300 点、裁剪到最近 3 个自然日。历史按 Unix 时间对齐分桶，每桶保留最后一个样本（包含边界部分桶时最多 301 点），不代表桶平均、窗口总量或整个窗口的 P95。请求取消会中止扫描。

标准 JSON 响应的 `payload`：

| 字段 | 类型 | 说明 |
|------|------|------|
| configured | boolean | 本代配置是否提供指标端点 |
| interval | integer | 采集间隔秒数，大于 0 表示启用，禁用时为 0 |
| state | string | 采样状态：`unconfigured` / `disabled` / `waiting` / `warming` / `ready` / `partial` / `no_metrics` / `fetch_failed` / `parse_failed` |
| storageState | string | 独立历史 IO 状态：`waiting` 未完成恢复/IO、`ready` 最近读写正常、`failed` 最近读取或写入失败；不等于采样失败或逐样本 fsync |
| lastAttemptAt | integer | 本次进程最近一次采样尝试结束时间，Unix 秒，尚未尝试为 0 |
| stale | boolean | 超过 `max(3 × interval, 60)` 秒未更新或采集禁用；不是上游失败状态的替代 |
| latest | object? | 最新成功样本，未采到时省略；失败保留上一次成功样本及失败状态 |
| records | object[] | 历史样本，无数据时为 `[]` |
| from / to | integer | 实际查询区间 Unix 秒；最新查询 `from=0` |
| bucketSeconds | integer | 历史降采样桶宽，最新查询为 0 |

`latest` / `records[]` 格式：`{ts, epoch, data}`。`ts` 是 Unix 秒，也表示最近成功采样时间；`epoch` 是不透明的连续采样标识，进程/采集器重启、累计量下降、标签序列变化或采集失败/断档后改变。速率使用实际采样间隔计算，不重复保存计算周期。

`data` 内所有数值均可省略，省略表示未知，不是 0：

| 字段 | 单位 | 说明 |
|------|------|------|
| requestsPerSecond | req/s | 逐序列累计请求数差分后汇总 |
| ingressBytesPerSecond / egressBytesPerSecond | B/s | 请求/响应累计字节差分 |
| http5xxPercent | % | 有状态码的响应样本中 HTTP 5xx 比例；不等于 Caddy handler 错误率，不把 handler errors 相加 |
| latencyMs | ms | 区间请求耗时总和 / 请求数，APISIX 毫秒、Caddy 秒统一为毫秒 |
| p95LatencyMs | ms | 合并同分桶直方图的区间估算，桶不兼容或落在无限桶时省略 |
| activeConnections | 个 | 仅 APISIX，Nginx `active` 连接 |
| inFlightRequests | 个 | 仅 Caddy，处理中的代理请求，不是 TCP 连接 |
| etcdReachable | 0/1 | 仅 APISIX，etcd 可达性；缺指标省略 |
| healthyUpstreams / unhealthyUpstreams | 个 | 仅 APISIX，健康检查记录数量，不是配置上游对象数 |

零请求时请求/流量速率可以为 0，延迟和 5xx 比例省略。首次或基线失效时速率省略，瞬时连接数仍可显示。抓取/解析失败、没有任何所需指标不写空成功样本、不推进成功时间。上游异常返回 `200` 和明确状态；监控服务不可用为 `503`，本次历史读取失败为 `500`。存储写入故障不影响最新缓存读取，通过独立 `storageState=failed` 报告；成功读取不能掩盖尚未恢复的写入故障。

采集复用管理员配置的指标地址（见 [metrics.md](metrics.md)），不使用管理凭据、不接受查询 URL、不跟随重定向，单次超时 5 秒、响应上限 16 MiB、业务样本上限 20000。APISIX/Caddy 各自独立串行采样，慢网关不阻塞主机或容器采集。

必须自行启用网关指标，查询不会修改网关配置。APISIX 仅覆盖启用 Prometheus 插件的流量。Caddy 仅汇总 `handler=reverse_proxy`，不含静态文件与重定向；复杂代理链可能多次执行 handler，不能解释为全站唯一请求数。缺少本版本支持的指标时返回 `partial` 或 `no_metrics`，不要用 0 代替。

APISIX 和 Caddy 独立存写，分别使用 `server.rootDirectory/monitor/apisix_YYYY-MM-DD.jsonl`、`caddy_YYYY-MM-DD.jsonl`；各自恢复和查询自己的记录，并按内部目标标识过滤，切换指标地址后不混用历史。响应分别为 `monitor.ApisixMonitorResult`、`monitor.CaddyMonitorResult`：Caddy 不返回 APISIX 连接/健康字段，APISIX 不返回 Caddy 在途请求字段。每代启动后台以 5 秒扫描预算恢复历史，不在全局重载临界区扫描文件；请求取消和恢复超时不记为存储故障。采集禁用后仍恢复历史并独立清理旧文件，最新卡片不把旧采样当作当前值。历史写入在各自采集任务中同步完成（无第二个异步队列，不逐样本 fsync），故障至少间隔 30 秒尝试重开；读成功不能清除写故障，成功写入后恢复。失败期间不缓存待写样本，可能留下历史缺口。该接口不提供精确全窗口统计；需要长周期分析时使用外部 Prometheus。

---

## 升级程序

```bash
isrvd_post "/overview/upgrade"
```

需要 `POST /api/overview/upgrade` 权限。提交后立即返回 HTTP 200（`payload` 为空），仅表示已受理；后台检查、下载、校验并替换二进制，成功后约500ms重启。重复提交不会启动第二次升级，失败详情记录在升级日志中，不提供任务ID或状态查询。

二进制升级沿用检查时缓存的固定版本地址，缓存过期后重新检查。官方直链下载或解包失败时只重试另一平台的同一标签、同一架构包。解压时检查 gzip 完整性，解压总量上限为 512 MiB。原升级服务提供 `checksum` 时校验解压后二进制的 SHA256，此时只使用指定包。超时或取消会清理临时文件。

二进制和容器升级通过 `GET /api/overview/version?current=1` 的运行版本变化确认完成，最多等待 5 分钟；提交遇网络中断不重发，返回业务 `503` 时立即结束等待。

Docker 容器升级仍通过临时 docker-updater 容器执行，不改变部署流程。

> ⚠️ 升级操作会重启服务，请确保已保存所有工作。

---

容器统计页按容器名称关联最近一小时历史与实时 Stats，时间戳均为服务端 Unix 秒；实例重建后按名称重新定位，路由切换和卸载后忽略旧响应。名称变更或超过三天保留期的历史无法关联。

## 前端路由

| 路径 | 说明 |
|------|------|
| `/overview` | 资源概览（主机实时指标、资源趋势、容器负载及 APISIX/Caddy 网关监控） |
| `/local/monitor` | 详细监控页面（时间范围选择：5分钟/1小时/6小时/12小时/24小时；5分钟模式加载一次历史后使用 `since=0` 实时单点轮询） |

详细监控页面切换时间范围、隐藏或离开时取消进行中的请求。5 分钟模式恢复可见时补拉历史与实时数据，期间保留已显示的图表。首次加载失败后，实时轮询取得数据即可恢复图表。

资源概览每 5 秒刷新主机快照，CPU 与内存图表支持最近 5 分钟、1 小时和 6 小时；网络速率按相邻快照的网卡字节计数计算，无流量或缺采样时显示空轨道。Docker 区每 30 秒刷新容器状态；有监控权限时可查看运行中容器的内存合计与按 CPU 或内存排序的前三名。概览批量读取后台样本并匹配运行中的容器，内存合计需所有运行中容器都有有效采样。后台采集禁用或受管节点尚未支持批量读取时使用实时查询，实时查询最多并发 4 个，列表定时刷新不会重置未完成的采样队列。采样期间每 5 秒分批展示，结束时立即更新，已退出的容器不参与统计。实时样本有效期为 90 秒。完整列表可从「Docker 服务 → 容器」进入，各区块按路由权限独立显示。

APISIX/Caddy 的监控权限与管理列表权限独立。节点报告了指标来源时，仅有监控权限的账号也能看到指标与曲线。管理数量统计移至区块底部，与 Docker 底部统计采用同一紧凑布局（移动端两列、宽屏四列），仍按各管理路由权限显示；APISIX 部分资源查询失败时保留其余统计，未取得的计数显示「—」；不再显示重复的监控子标题、常驻口径说明、顶部采样状态文案和采样时间；时间范围切换位于各网关卡片标题右侧，两端独立选择，仅有对应监控权限时显示；保留加载 busy 状态及历史存储异常、采集禁用提示。请求速率、5xx 比例、平均延迟及连接/在途请求以数字展示，请求/流量趋势支持 5 分钟、1 小时、6 小时，耗时切换显示平均与 P95。首次加载历史后按采集间隔读取最新缓存，直接使用后端历史分桶、实时仅更新尾桶。首次请求失败按 15 秒重试，后续请求失败按采集间隔重试并补拉历史；未配置或禁用时每 60 秒低频刷新，自动感知其他会话启用采集。存储恢复/异常时重试历史，历史查询失败退回最新缓存，保留原曲线并单独提示历史存储异常，不让磁盘故障冒充网关采样失败。页面隐藏/卸载停止轮询并取消请求，恢复可见时补拉历史。失败或过期的读数显示「—」，历史保留且重置/断档不连线。

Docker 排行的每个容器独立展示 CPU 和内存使用率趋势。Docker 标题栏可按最新 CPU 或内存占用排序，并为所有容器切换最近 5 分钟、1 小时或 6 小时窗口。CPU 使用率按 Docker 主机逻辑 CPU 数归一化，内存使用率按容器内存上限计算。历史按容器实例查询，最新采样补到曲线末尾，缺失指标或采样断档时曲线留空。

Swarm 排行按服务汇总 CPU 核数与内存字节数，支持同样的时间窗口。页面使用所选 Manager 的任务列表核对服务和运行副本，按 Docker Swarm 节点 ID 合并并去重。单机模式读取当前引擎。中控模式下另有节点列表权限时读取已连接的受管节点，节点恢复后重新拉取该窗口。卡片按所选指标的已采集用量排序，缺样时标明当前覆盖副本数。历史按各时点的样本绘制，缺样或参与聚合的任务变化时断线。

单机模式（`ISRVD_MODE=server`，默认）直接展示本机资源。容器负载在 Docker 可用且具有容器列表权限时显示。

资源概览使用所选节点的 `probe` 和当前账号的路由权限。Docker、Swarm 和网关管理统计随对应服务可用性显示。APISIX 与 Caddy 的监控指标、趋势及时间范围仅在该节点报告已配置指标来源且账号具有对应监控权限时显示。

中控模式下，有节点列表及主机监控权限的成员可比较中控和受管节点的 CPU 和内存指标。选中卡片排在首位，并显示磁盘用量、容量和网络速率。宽屏时卡片横跨两列，占一行高度，只有一个节点时铺满。页面下方展示所选节点的资源趋势、主机详情和容器负载。其他在线节点每 15 秒刷新一次。
