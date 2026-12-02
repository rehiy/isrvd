# AGENTS.md — isrvd Agent 操作指南

> 本文件是 `isrvd` 仓库根规范入口。子目录可有专项 `AGENTS.md`，目标：可执行、可验证、低歧义。

---

## 1) 指令优先级

冲突时：用户明确需求 → 安全稳定性 → 本规范 → 现有代码风格
无法消解时：不泄露敏感信息、不引入破坏性变更、不修改需求范围外逻辑

---

## 2) 工作流

- **先理解再改动**：定位模块、调用链、类型与边界，不基于猜测修改
- **小步提交**：最小可行改动，每步可解释"为什么改、改了什么、如何验证"
- **变更后验证**：执行相关静态检查；无法完整验证时说明风险
- **同步更新文档**：外部可观察的 API、配置、数据结构、工作流或脚本用法发生变化时同步文档；纯重构、格式整理和内部并发封装无需制造无意义文档差异

---

## 3) 项目架构

### 实际依赖方向

仓库不是单一线性依赖链，当前 import 边界为：

```text
server/cmd/server ────────────→ server/config + server/app + server/gateway + server/service/{account,node,notify}
server/cmd/openapi-gen ───────→ server/openapi（不 import 业务包）
server/gateway ───────────────→ server/service/node + server/i18n + pkgs/helper
server/config ────────────────→ pkgs/cstore
server/service/node ──────────→ server/config + server/i18n + pkgs/cstore + libgo/wstunnel
server/service/{account,apisix,...} → server/config / pkgs/*
server/service/{docker,webssh} → server/service/shell（终端桥接复用）
server/service/cron → server/service/notify（任务失败）；主机资源告警由 app 注入 monitor 的用量消费回调接入 notify
server/service/monitor → server/service/{local,docker,apisix,caddy,swarm}（来源读取与领域转换）+ pkgs/docker（原始容器 stats）
server/service/metrics → server/config + server/service/{monitor,docker} + pkgs/prometheus（只读历史及来源指标映射；网关原文函数由 app 注入）
server/service/{local,docker,apisix,caddy} → pkgs/prometheus（协议抓取、解析、累计量差分和文本编码）
server/service/notify ────────→ server/config + pkgs/apisix + libgo/certify（证书到期检测，客户端由 app 注入；Caddy 证书经 `notify.CaddyCert` 由 app 适配，notify 不依赖 service/caddy）
server/app ────────────────→ server/config + server/service/{account,apisix,monitor,...} + pkgs/* + server/i18n + public
server/service/{compose,docker,metrics,node,shell,system} → server/i18n（TC 或 TR；i18n 只依赖标准库）
```

- `pkgs/`：底层客户端、存储适配、SDK 类型转换及跨服务复用的基础能力；不依赖 `server/` 下任何包
- `server/service/{account,apisix,...}`：业务组合、参数校验、稳定 API 类型转换；服务构造函数接收配置快照或已构造的能力，底层客户端通常由所属服务构造；不得依赖 `server/app`、`server/gateway`、`server/cmd/server` 或通过仓库内包依赖 Gin。第三方 SDK 自身内部依赖 Gin 不受此限（需要请求信息时接收 `*http.Request`、`context.Context` 或普通结构体）
- 来源读取与业务转换归对应模块：`local/host_source.go` 读取系统与设备，`host_stat.go` 定义主机展示转换、过滤与派生使用率，`host_metrics.go` 定义指标映射；`docker/container_snapshot.go` 定义容器样本与资源投影，`container_metrics.go` 提供指标映射；APISIX/Caddy 的 `monitor_convert.go` 管理来源指标选择、单位、健康口径与差分基线；`swarm/resource_source.go` 读取拓扑，`resource_convert.go` 纯归并任务样本、去重和业务分桶，不访问历史。来源模块不得依赖 `monitor`。
- `pkgs/prometheus/`：`client.go` 抓取与响应限长，`decode.go` 协议解析，`series.go` 序列身份、累计量差分与重置，`text.go` 文本编码和标签转义。不得包含网关白名单、业务健康判断或历史策略。网关读取独立于管理 API 探活。
- `server/service/monitor/`：只编排来源与转换器，管理采样调度、并发、状态、缓存与历史；`local_monitor.go` 保留公开 `Collector`，只组合主机/Docker 来源、配置快照、历史清理与启停；`host_monitor.go`、`docker_monitor.go` 各自拥有来源状态、存储及采样任务，并完成实时采集与后台保存，`sampling.go` 负责共享采样循环、采集与写入状态及样本有效期；`history_record.go` 定义主机/容器存储记录，`history_store.go` 实现存储，`history_scan.go` 按日期扫描并维护稀疏偏移，`history_policy.go` 统一保留窗口、桶宽与过期文件清理，`history_query.go` 查询记录历史；`container_query.go` 持有容器增量索引并提供样本读取和只读资源投影；`gateway_sampler.go` 负责单端点采样与生命周期，`gateway_query.go` 查询网关状态与历史，`apisix_monitor.go`、`caddy_monitor.go` 和 `swarm_query.go` 为薄装配/查询入口。各来源流水线保留独立生命周期，不另设共享监控包。Swarm 用量复用 Docker 样本，不重复采集；`metrics/local_export.go` 读取已保存记录后调用来源指标映射，不触发采样。
- `server/app/`：Gin HTTP/WebSocket 入口、路由索引、中间件与响应封装。`services.go` 的 `serviceGeneration` 持有配置快照、服务对象及后台任务，`lifecycle.go` 负责重载切换与退出。APISIX/Caddy 重试只更新当前代际的可用性快照，供指标和证书告警回调读取。采集状态通过 monitor 的读取函数注入 `metrics`，不重复转换状态类型。
- `server/gateway/`：中控模式的网关（节点管理 API、`/n/<节点ID>/` 转发、受管机隧道入口），以 `http.Handler` 形式由 `cmd/server` 装配；不依赖 `server/app`、`server/config` 与 `server/service/account`（编译期只经 `service/node` 间接依赖 `config`），与账户体系的唯一接缝是 `Options` 里的 `UserHeader`、`TrustIdentity`、`CredentialHeaders`（实现见 `service/account/gateway.go`：`TrustGatewayIdentity` 内部身份头的清理与重建、`GatewayCredentialHeaders` 凭据头清单；center 模式下回环来源的身份头由 `account.Auth` 自行识别，认证中间件不感知模式），网关内不得直接读取配置或调用认证函数；无业务含义的 HTTP 小工具（`RemoteHost`、`IsWebSocket`、`MuxPattern`）统一放在 `pkgs/helper`，不得在各处重复实现；页面一律由 webview 提供；`?token=` 的适用范围与 isrvd 保持一致，由 `cmd/server` 通过 `Options.QueryTokenRoutes`（来自 `app.GatewayRoutes()`）注入，不得在网关里另写一份路由清单；需要转发的业务模块同样由 `cmd/server` 通过 `Options.NodeModules`（同样来自 `app.GatewayRoutes()`，默认全部转发，仅 `app/gateway.go` 的 `centerModules`（`account`、`copilot`）不转发，新增中控专属模块时只改这一处）注入，网关不维护模块白名单；节点管理路由元信息统一由 `service/node.PermissionRoutes()` 提供，中控权限目录与网关注册共用，Gin 路径到 `http.ServeMux` 模式的转换统一用 `helper.MuxPattern`；节点管理及业务转发经 `Options.Authorize`（`app.GatewayAuthorize`，位于 `app/gateway.go`，一次完成认证与路由权限校验）放行，禁止仅以是否登录放行；上游不可达返回 502，不得当作未登录（401）；操作经 `Options.Audit`（`app.Audit()`，写入 app 当前的审计服务，重载后自动指向新实例）按 isrvd 审计基线记录，不得另建 `AuditService` 写同一目录；会随配置重载变化的值（如 `allowedOrigins`）以函数传入、每次读取，不得在启动时固化
- 节点模块按职责组织：`service/node/node.go` 定义持久化实体 `Node` 与在线响应 `NodeInfo`，`store.go` 只持久化 `Node` 并返回提交快照，`auth.go` 聚合认证、限流与 token 处理，`session.go` 管理会话与传输，`agent.go` 含两端共用的协商协议（版本、`AgentInfo`、能力标识）与受管机常连客户端（隧道流按首字节分流为 HTTP 与端口转发流），`proxy.go` 只负责改写目标并转发、不处理用户凭据（凭据由网关 `withoutCredentials` 在转发前剥离），`portmap.go` 定义端口转发规则与校验，`portmap_wire.go` 是两端共用的线路头部、UDP 分帧与中继工具及受管机侧转发流处理入口，`portmap_listener.go` 是中控侧 TCP/UDP 监听器与规则生命周期（监听范围与地址来自配置文件 `portmap` 分区，由 `config.PortMapConfig` 提供校验与判定，服务创建时读取一次，修改后重启生效）。网关的节点 HTTP/WebSocket 接入、转发、启动数据聚合、中间件、响应分别放在 `gateway/{node,proxy,bootstrap,middleware,response}.go`，`gateway.go` 只负责装配与路由。部署环境配置在 `server/config/cluster.go` 定义、读取与校验，端口转发配置在 `server/config/portmap.go`。
- `server/openapi/`：OpenAPI 文档生成核心，静态解析 `server/app`、`server/service`、`server/config`、`pkgs` 源码（只读文件，不 import 任何业务包）；入口是 `server/cmd/openapi-gen`（仅参数解析与写文件）。一次 `Generate` 使用独立的 `generator`，状态不得放在包级变量
- `server/cmd/server/`：`main.go` 按 `config.Init → run` 初始化并启动；`launch.go` 按环境变量 `ISRVD_MODE`（`server`/`center`/`agent`）装配并调用 `app.StartApp`，是唯一的组装点，业务逻辑不得写在这里。构建与运行一律用包路径 `./server/cmd/server`（含多个文件，不能再用单文件路径）

### 禁止

- `pkgs/` 反向依赖 `server/`，业务 service 依赖 HTTP 适配层，或 OpenAPI 生成器 import 业务包；CI 以 `go list` 的生产依赖图检查，不扫描注释或源码中的路径字符串
- `handler` 中堆叠业务逻辑或直接从配置创建外部客户端；由所属 service 构造客户端，供其他服务复用的能力由组装层注入

### 内聚与耦合

- 同领域功能聚合同包（`pkgs/docker/`、`pkgs/swarm/`、`pkgs/caddy/`），类型就近定义，不集中 `types.go`
- 层间通过接口或注入解耦；前端全局状态通过 Pinia `usePortal()` 聚合访问
- 单一职责：Handler 只管 HTTP，Service 只管业务
- 前端结构：`webview/src/service/types` 按域拆分类型，页面复用统一卡片、表格、移动端双视图和操作按钮语义色
- 判定：改一个功能只需改一处；若需同时改多个包同名函数，说明内聚不足

---

## 4) 代码变更同步文档规范

外部行为变化时必须同步相关说明文档，确保文档与代码一致。仅移动代码、抽取辅助函数、修复缩进、返回对象快照化等不改变外部契约的修改，不要求更新 API 文档。

### 适用范围

所有涉及以下外部可观察变更的场景：

- 新增/修改/删除 API 路由或参数
- 新增/修改/删除 数据结构（Request/Response 字段）
- 新增/修改/删除 业务逻辑或工作流
- 新增/修改/删除 配置项或环境变量
- 新增/修改/删除 Shell 脚本中的命令或参数

### Docs 文件结构

```
docs/
├── SKILL.md                      ← 索引 + 决策树 + 常见工作流
├── multi-node.md                 ← 集中管理（部署、参数、行为与边界）
├── permissions.md                ← 路由权限模型与权限点参考
├── gpu-monitoring.md             ← GPU 检测方式、采集指标与容器部署注意事项
├── scripts/
│   ├── api.sh                    ← Bash API 调用封装
│   ├── api.js                    ← JavaScript API 调用封装
│   └── api.py                    ← Python API 调用封装
└── references/
    ├── docker/{containers,images,networks,volumes,registries}.md
    ├── swarm/{info,services,tasks}.md
    ├── apisix/{routes,upstreams,consumers,ssl}.md
    ├── caddy/{routes,servers,certs,config,basic-auth}.md
    ├── metrics.md
    ├── system/{config,account,filer,cron}.md
    ├── ssh/{hosts,sftp}.md
    ├── node/nodes.md
    ├── copilot.md
    ├── overview.md
    ├── compose.md
    ├── local.md
    └── shell.md
```

### 需要同步更新的文件

| 代码变更位置 | 需同步更新的文档 |
| --- | --- |
| `server/app/ctrl_docker*.go` | `docs/references/docker/` 下对应资源文件 |
| `server/app/ctrl_swarm.go` | `docs/references/swarm/` 下对应资源文件 |
| `server/app/ctrl_apisix.go` | `docs/references/apisix/` 下对应资源文件 |
| `server/app/ctrl_caddy.go` | `docs/references/caddy/` 下对应资源文件 |
| `server/app/ctrl_compose.go` | `docs/references/compose.md` |
| `server/app/ctrl_cron.go` | `docs/references/system/cron.md` |
| `server/app/ctrl_metrics.go` | `docs/references/metrics.md` |
| `server/app/ctrl_system.go` / `ctrl_account.go` | `docs/references/system/` 下对应文件 |
| `server/app/ctrl_filer.go` | `docs/references/system/filer.md` |
| `server/app/ctrl_webssh.go` | `docs/references/ssh/` 下对应文件 |
| `server/app/ctrl_copilot.go` | `docs/references/copilot.md` |
| `server/app/ctrl_overview.go` | `docs/references/overview.md` |
| `server/app/ctrl_local.go` | `docs/references/local.md` |
| `server/app/ctrl_shell.go` | `docs/references/shell.md` |
| `server/gateway/`、`server/service/node/` | `docs/references/node/` 下对应文件，部署与行为变化同步 `docs/multi-node.md` |
| `pkgs/*/`（数据结构变更） | 对应 docs 文件中的字段表 |
| 新增路由/模块 | `docs/SKILL.md` 索引表 + 决策树、`docs/permissions.md` 权限点表 |
| API 调用脚本变更 | `docs/scripts/api.sh`、`api.js`、`api.py` 中受影响的实现 |
| 构建/开发脚本用法变更 | `README.md` 中对应的构建或开发说明 |

### 执行步骤

1. **识别影响范围**：修改代码后，定位对应的 docs 文件（按模块+资源查找）
2. **同步更新文档**：
   - API 变更 → 更新对应 docs 文件的 bash 用法、请求体、响应字段
   - 数据结构变更 → 更新字段表，确保与 Go struct json tag 一致
   - 新增路由 → 在 `SKILL.md` 索引表和决策树中添加条目
3. **验证格式**：所有 API 必须以 `isrvd_get/post/put/patch/delete/upload` bash 用法为主要表达方式，不得只写 HTTP 格式

### 注意事项

- 文档中标注"只读"的字段（如 `create_time`、`update_time`、`id`）也必须列出
- 请求体和响应体中的字段必须与 Go struct 的 json tag 完全一致
- 路由路径必须与 `ctrl_*.go` 中的注册路径完全一致
- 每个 API 端点必须有对应的 bash 示例，不能只写 `GET /api/...` HTTP 格式

---

## 5) 后端编码规范（Go）

### import 分组与排序（强制）

- 自有 Go 源码（含测试）按 **标准库 → 第三方包 → 当前模块本地包 `isrvd/...`** 排列；不存在的类别省略，相邻非空类别之间空一行。同一类别不因业务模块、目录或第三方域名额外拆组。
- 标准库以项目目标 Go 工具链的 `go list std` 为准；第三方包包括所有非标准库、非当前模块的依赖，不仅是 `github.com/...`，也包括 `golang.org/x/...`、`go.opentelemetry.io/...` 等。
- 分组后由 `gofmt` 按导入路径排序；`gofmt` 不会自动建立上述三类分组，不能以格式化通过代替分组检查。保持已有别名及 `_`、`.` 导入，不借格式整理改名或修改业务代码。
- 只有一个包的单行 import 保持单行；cgo 的 `import "C"` 及紧邻的前置注释、`#cgo` 指令保持原位，普通 import 另按上述规则分组。
- 生成文件与第三方源码不手工整理；需要改变时修改生成器或上游来源。不得将 `node_modules`、`vendor` 或构建输出纳入自有源码的批量格式整理。

### import 别名（强制）

- 默认不加别名：包声明名可直接使用时不写别名，能写 `docker.ContainerSample` 就不要写 `dockerSvc "..."`。
- 只有四种情况允许加别名：
  1. 包声明名与同文件内其他导入同名，如 `isrvd/pkgs/docker` 与 `isrvd/server/service/docker`、`isrvd/pkgs/swarm` 与 `github.com/docker/docker/api/types/swarm`、同一上游的两个 `service` 子包；
  2. 包声明名与当前包同名，如 `package apisix` 内导入 `isrvd/pkgs/apisix`、`package gpu` 内导入 `github.com/jaypipes/ghw/pkg/gpu`；
  3. 包声明名与标准库同名词冲突，如 `.../tencentcloud/common/errors`（声明为 `errors`，与标准库 `errors` 冲突）；
  4. 包声明名不可直接使用，如 `github.com/prometheus/client_model/go` 声明的是 `io_prometheus_client`。
- 必须加别名时按「来源前缀 + 包语义」命名，同一来源的前缀全仓一致，全小写、不加下划线，禁用 `a`、`ac`、`th` 这类单字母或无业务含义的缩写：
  - `isrvd/pkgs/*` → `pkg<Name>`：`pkgApisix`、`pkgCaddy`、`pkgCompose`、`pkgSwarm`
  - `isrvd/server/service/*` → `svc<Name>`：`svcDocker`
  - 外部上游同名包 → 上游项目名或上游目录名：`dockerswarm`、`ghwgpu`、`openapiutil`、`teautil`、`tchttp`、`tcerrors`
- 声明名不可用时沿用生态既有短名，不另造新词：`client_model/go` 固定用 `dto`；`crypto/rand` 在以随机为语义的文件中固定用 `crand`，避免与 `math/rand` 混读。
- 同一文件内同一上游的多个子包，别名要成体系且互相可区分，不得出现两个语义相同的别名指向不同包。
- 改别名必须同步改完所有引用点；不得用 `.` 导入或 `_` 导入绕过同名冲突。

### HTTP 与响应

- 状态码用 `net/http` 常量；HTTP JSON 响应统一走 `server/app/response.go` 的 `respondSuccess`、`respondError`、`respondResult`
- `respondResult` 仅用于“成功 200、service 错误 500”的标准查询；需要自定义成功文案时用 `respondResultMsg(c, "中文提示", data, err)`（无数据负载传 `nil`）；需要 400/404/503 等其他状态码时显式调用对应响应函数。`server/openapi`（入口 `server/cmd/openapi-gen`）识别 `respondSuccess`、`respondResult`、`respondResultMsg` 三者推断响应类型，新增响应封装函数时须同步更新生成器
- 绑定优先 `ShouldBindJSON/ShouldBindQuery/ShouldBindURI`，绑定失败返回 `err.Error()`
- WebSocket 统一用 `wsConfig.Handler()`，不在 handler 中定义私有配置

### 错误处理

- 禁止 `fmt.Errorf(err.Error())`，使用 `fmt.Errorf("...: %w", err)` 包装
- `pkgs` 调外部失败时透传原始错误；仅本层自有逻辑失败时加上下文

### 命名与日志

- 缩写全大写：`CPU`、`ID`、`URL`、`HTTP`、`JWT`、`CORS`；JWT 相关标识使用 `JWT`、`JWTCheck`、`JWTUsername`
- 日志统一 `logman`，禁止 `log.Println`/`fmt.Println`；使用键值对不拼接字符串

### 方法命名规范（强制）

**Handler（`server/app/`）** — 格式：`{module}{Resource}{Action}`

| 操作 | 命名模式 | 示例 |
| --- | --- | --- |
| 列表 | `{module}{Resource}List` | `dockerContainerList`、`apisixRouteList` |
| 单条 | `{module}{Resource}Inspect` | `dockerImageInspect`、`swarmNodeInspect` |
| 创建/更新/删除 | `{module}{Resource}Create/Update/Delete` | `apisixRouteCreate`、`dockerImageDelete` |
| 操作/动作 | `{module}{Resource}Action` | `dockerContainerAction`、`swarmNodeAction` |
| 状态切换 | `{module}{Resource}StatusPatch` | `apisixRouteStatusPatch` |
| 日志/统计 | `{module}{Resource}Logs/Stats` | `dockerContainerLogs`、`dockerContainerStats` |

**Service / Pkgs（`server/service/{account,apisix,...}`、`pkgs/`）** — 格式：`{Resource}{Action}`（去掉类名前缀）

| 操作 | 命名模式 | 示例 |
| --- | --- | --- |
| 列表/单条/查询 | `{Resource}List` / `{Resource}Inspect` / `{Resource}` | `RouteList()`、`ImageInspect(id)`、`Stat(ctx)`、`Probe(ctx)` |
| 获取详情 | `{Resource}Inspect` | `NodeInspect(ctx, id)` |
| 创建/更新/删除 | `{Resource}Create/Update/Delete` | `RouteCreate(req)`、`RouteDelete(id)` |
| 状态切换 | `{Resource}StatusPatch` | `RouteStatusPatch(id, status)` |
| 特殊操作 | `{Resource}{Verb}` | `ContainerAction(id, action)`、`WhitelistUserCreate(...)` |

- **查询接口不加 `Get` 后缀**：方法名本身已表达"获取"语义（`Stat()`、`Probe()`、`Info()`、`JoinToken()`、`ConfigAll()`），查询方法保持 `Stat()`、`Probe()` 等形式
- **`Get` 仅用于必要场景**：当方法名去掉 `Get` 后会与已有方法冲突或语义不明时，才可保留 `Get` 后缀
- **模块前缀**：`docker`、`swarm`、`apisix`、`caddy`、`account`、`system`、`filer`、`compose`、`cron`、`node`（`server/gateway` 的处理函数同样遵循 `{module}{Resource}{Action}`，如 `nodeCreate`）
- **资源名**：单数形式，不重复模块语义
- **禁止**：`动词+资源` 命名（`CreateRoute`、`ListContainers`、`apisixCreateRoute`）
- **注意**：类名为 `Docker` 时 `ContainerList` 不缩写为 `List`；类名为 `Apisix` 时 `RouteList` 不缩写为 `List`

### 文件内组织

文件内顺序（自上而下）：

1. **共享的 const/var 定义** — 被多个函数或多个文件使用、无单一归属的包级常量/变量，放在 import 之后、类定义之前
2. **类定义、初始化函数** — struct 定义及其 `New*` 构造函数紧随其后
3. **类共有函数、私有函数** — 业务方法按逻辑分组排列
4. **独立的辅助函数** — 非业务入口的内部工具函数统一放在文件末尾，用 `// ─── 辅助函数 ───` 注释标记

**就近定义优先于上面的固定顺序**，判定标准是「该声明是否被共享」，而不是「它出现在文件第几个」：

- 只服务单个函数的 const/var/类型**紧贴该函数**，不因「包级声明应在顶部」而上提（如 `server/service/filer/service.go` 的 `previewContentTypes` 紧贴 `PreviewContentType`，`server/service/overview/version.go` 的缓存变量紧贴 `CheckVersion`）
- 类型专属枚举紧贴其类型定义，不移到文件顶部（如 `pkgs/cstore/store.go`、`server/service/copilot/agui/event.go` 的 `EventType` 枚举）
- 禁止把函数专属的类型集中堆到文件顶部
- 某声明已紧贴它所服务的函数时，即使文件中更靠前的函数也引用了它，仍保持就近；**不要**为消除「先引用后定义」而把它上提到顶部（Go 允许同包内声明顺序任意，不影响编译）。例如 `server/service/notify/fault.go` 的 `containerFaultState` 紧贴 `checkContainer`，但更靠前的 `NewFaultWatcher` 同样引用它
- 不得以「声明出现在首个 type/func 之后」作为唯一判据——只有共享声明才适用第 1 条，函数专属声明适用就近原则

其他规则：

- handler 私有的 URI/query/body 小结构体放在 `server/app` 对应控制器；跨 handler 复用或参与业务校验的 Request/Response 放在对应 service 包（`server/service/{account,apisix,...}`）；SDK 转换模型放在 `pkgs`
- 避免跨包重复定义语义相同结构体

### 请求处理、权限与审计基线

**错误处理与响应**：

- 状态码一律使用 `net/http` 常量；成功用 `respondSuccess(c, "中文提示", data)`，service 调用结果统一用 `respondResult(c, data, err)`
- **绑定错误分流**：handler 若设置了 `http.MaxBytesReader`（如在线编辑的 `maxEditableJSONBytes`），其 `ShouldBindJSON` 必须用 `respondBindError`（把 `MaxBytesError` 转成 413 并给出友好提示）；未设大小限制的普通绑定用 `respondError(c, http.StatusBadRequest, err.Error())`
- 文件上传类接口走 `MaxUploadSize`：先用 `ContentLength` 预检，不走 `respondBindError`

**context 来源**：

- 请求处理路径一律使用 `c.Request.Context()`
- `context.Background()` 仅允许用于生命周期根、后台 goroutine 与优雅退出（`server/app/app.go` 生命周期、`lifecycle.go` 信号监听与优雅退出、`config/provider.go` 的 watch、cron 父 context、`server/cmd/server/launch.go` 的 agent 生命周期与网关优雅退出），禁止出现在请求处理路径

**服务 nil 契约**（新增服务时最易遗漏）：

- 外部依赖不可用时，相应的服务实例为 `nil`，而不是带错误的空对象
- 会被 nil 接收者调用的访问器（如 `Raw()`）必须做**接收者** nil 安全判断（`if s == nil`），例如未启用 Swarm 时仍可调用 `g.swarmSvc.Raw()`
- `CheckAvailability` 只校验内部字段，由调用点保证接收者非 nil；服务构造成功后才将 `CheckAvailability` 注册到代际可用性快照
- `availableServices.probes` 同时承担可用性判断与探活：key 存在即模块已就绪（`isServiceAvailable`），value 为探活函数（无需探活的本地模块如 `ssh` 注册为 `nil`）；新增可选模块在 `optionalModules` 登记后，用 `available.markReady(module, probe)` 标记就绪，发布后的快照不可原地修改
- 路由的 `Module` 用于权限归类，`AvailabilityModule` 可指定实际依赖的模块。`/monitor/*` 按来源分发给各自的监控服务，其中 `/monitor/swarm` 由 Docker 探活决定可用性。

**服务构造函数签名按能力分级**：

| 能力 | 签名 | 示例 |
| --- | --- | --- |
| 不会失败 | `NewService() *Service` | `account`、`filer`、`shell`、`overview`、`copilot` |
| 可能失败 | `NewService(...) (*Service, error)` | `docker`、`webssh`、`apisix`、`caddy`、`compose`、`swarm` |
| 需要探活 | 额外接收 `ctx context.Context` 首参 | `apisix`、`caddy`、`swarm` |

**路由的 Module 与 Label**：

- `Module` 驱动服务可用性判断（`isServiceAvailable`），`Label` 用于权限校验失败时的提示文案
- 权限匹配依据是 `METHOD /api/path`（`PermCheck` 内 `routeKey := method + " " + path`），不是 `Label`；创始人（`Founder`）跳过全部权限校验
- 路由条目可能跨行（Handler 为内联闭包时字段在后续行），核查完整性时不能只按单行匹配

**访问级别与审计缺省值**：

- `Access` 缺省为 `AccessPerm`（需具体权限）；匿名必须显式声明 `AccessAnon`（目前仅登录相关接口与 `/overview/bootstrap`）；`AccessAuth` 表示登录即可访问
- `Audit` 缺省为 `AuditByMethod`：审计所有非 GET 请求**以及所有 WebSocket**；高频 GET 轮询天然豁免，需要豁免的写操作必须显式 `AuditIgnore`
- 给 POST 路由设置 `AuditAlways` 是冗余的（POST 在 `AuditByMethod` 下本就会被审计），GET 路由需要强制审计时使用 `AuditAlways`

### 配置结构体与 Provider

- 顶层 `Config`（`server/config/types.go`）当前包含 `Schema`、`Server`、`Password`、`Passkey`、`OIDC`、`THA`、`Copilot`、`Notify`、`Apisix`、`Caddy`、`Docker`、`Monitor`、`Metrics`、`Marketplace`、`PortMap`、`Links`、`Members`
- `PUT /api/system/config` 使用 `system.ConfigPatch` 按分区提交：为 nil 的分区跳过更新，支持保留的密钥字段留空时沿用原值
- 应用故障告警阈值由 `config.ValidateNotifyUpdate` 严格校验 API 提交，`config.FaultAlertNormalize` 兼容旧配置；两者共用阈值规则，`0` 或缺省使用默认值，旧配置的越界值回退默认值且不自动开启告警
- 多节点部署仅通过环境变量 `ISRVD_MODE`、`ISRVD_CENTER_URL`、`ISRVD_NODE_TOKEN` 传入，由 `config.Init` 读取并通过 `config.Cluster()` 返回副本；不持久化到 YAML/etcd，不由配置 API 管理，修改后重启生效
- 中控端口转发是业务配置而非部署环境：监听范围与地址在配置文件 `portmap` 分区（`PortMapConfig{Range,Bind}`，可选分区，未配置为 `nil`；与 Docker 容器的端口映射无关），随配置持久化并可经 `GET|PUT /api/system/config` 管理；校验在 `validateSnapshot`，无效配置返回 `ErrInvalidPortMapConfig`（400）；`node.NewService` 读取一次，修改后重启生效
- `Server` 必须作为 `config.Server` 结构体统一访问，禁止重新展开为 `config.Debug`、`config.ListenAddr` 等包级散变量
- 镜像仓库 `DockerRegistry`（含 `Name`、`URL`、`Username`、`Password`、`Description`）
- 远程 Docker：`DockerConfig.TLS`（`DockerTLSConfig`，证书与私钥为 PEM 文本，不使用文件路径，以便随 etcd 配置同步）；`pkgs/docker.TLSConfig.Config(host)` 是唯一的校验与构造入口（`NewDockerService` 与 `system.dockerTLSMerge` 共用）；`DockerService.Remote()` 由 `Host` 地址决定（`tcp://` 且非回环，与 TLS 无关），为真时自身容器识别只用 overlay 路径、不按 IP/主机名匹配，并跳过 bind 源的本机检查
- 顶层配置分区使用指针并带 YAML 标签，配置持久化以 YAML 结构为准；`system.ConfigService.ConfigAll` 返回独立的 `ConfigView`，敏感分区只投影显式允许的响应字段，再复制投影以隔离配置快照

**配置 Provider / cstore 规范（强制）**

- `server/config/provider.go` 负责基于 `ISRVD_CONFIG` 初始化全局 `cstore.TypedStore[*Config]`、加载/保存配置、监听变更并发送 `ReloadCh`；禁止在业务层绕过 `config.Load/Save` 直接读写配置存储；业务数据（计划任务、SSH 主机/凭据）统一通过 `config.OpenData` 打开，随配置后端切换本地文件或 etcd，日志类数据仍写本地
- 存储适配由 `pkgs/cstore/` 负责：`store.go` 定义统一 `Store` 抽象和 URI 分发，`file.go` 处理本地 YAML 文件，`etcd.go` 处理 etcd URI，`typed.go` 负责 YAML 序列化/反序列化
- `ISRVD_CONFIG` 是唯一入口：普通路径/`file://` 使用本地 YAML；`etcd://` 使用 etcd；禁止新增 `CONFIG_PROVIDER`、`ETCD_ENDPOINTS`、`ETCD_CONFIG_KEY` 等平行入口
- etcd value 存储完整 `config.yml` 同款 YAML 文本，便于本地 YAML 与 etcd 互迁；禁止改为 JSON，避免敏感字段因 `json:"-"` 丢失
- etcd URI 中的 path 表示完整配置 key，且必须显式提供；系统配置推荐 key 为 `/isrvd/config`，标准形式：`etcd://user:pass@host1:2379,host2:2379/isrvd/config?scheme=http&timeout=5s&fallback=/path/config.yml`
- `fallback` 是本地 YAML 文件路径，且只在 etcd key 不存在时触发：读取该 YAML 后写入 etcd；etcd 连接失败、权限错误、超时、已有值解析失败均不得 fallback
- etcd 认证优先从 URI userinfo 读取；生产场景可用 `ETCD_USERNAME`、`ETCD_PASSWORD` 补充或覆盖；特殊字符必须 URL encode。环境变量由 `server/config/provider.go` 读取并经 `cstore.WithEtcdCredentials` 注入，`pkgs/cstore` 不直接读取环境变量
- `pkgs/` 不得硬编码 isrvd 业务策略（自身容器保护、文件头、命名前缀等）：此类策略由业务层通过注入点提供（如 `docker.DockerConfig.ContainerGuard`、`docker.ScriptRunOptions`），生成文件头由 `server/service/compose` 添加
- etcd watch 只允许做变更检测并发送重载信号；服务重建必须走 `server/app/app.go` 的 reload 流程，禁止在 cstore 层自动 `Apply` 或静默重建 service
- YAML 明文密码迁移属于 `server/config/migrate.go` 的兼容逻辑，禁止放入 `pkgs/cstore` 抽象或 etcd 存储适配

### 国际化（server/i18n）

- 中文（简体，`zh-Hans`）是源语言：代码里统一用中文书写提示文案，也是所有语言词典共同的 key；每种语言登记「中文原文 → 译文」，未登记的文案回落中文原文
- **新增语言只需新建 `server/i18n/lang_<code>.go`**，在 `init` 里调用 `i18n.Register(i18n.Language{Code, Tags}, map[string]string{...})`，运行时无需改动其他代码；为纳入脚本检查，还需将语言代码和文件名加入本端 `scripts/locale_utils.py` 的 `LANG_FILES` 映射；`Tags` 是能匹配到它的 BCP 47 标签（小写），匹配时逐级去掉末尾子标签（`zh-hant-tw` → `zh-hant`）
- 前后端工具独立：后端检查、导入、繁体生成及依赖放在根目录 `scripts/`，前端对应工具及依赖放在 `webview/scripts/`；两端不互相导入模块、调用脚本或读写对方词典。后端规则维护在 `scripts/locale_utils.py`，前端规则维护在 `webview/scripts/locale_utils.py`，各自保留 ECMAScript 空白语义（含 `U+FEFF`）；运行时恢复命令使用当前解释器与绝对路径。以下直接命令均在仓库根目录执行
- 两端 `locale_utils.py` 均为本地辅助模块，入口不反向依赖生成器；只读门禁 `python3 scripts/check-locale-contract.py` 核对空白、JSON 解码、导入协议、基础报告与退出码，是显式跨端契约检查，不是业务工具的运行依赖，也不读取业务词典；术语与语言例外允许本端独立演进
- 补全后端译文：`python3 scripts/check-go-locales.py [--strict]` 检查后端词典完整性，`python3 scripts/check-go-locales.py --worklist ja` 导出未译 JSONL（每行 `{"key","en"}`）；前端使用 `python3 webview/scripts/check-locales.py` 和 `--worklist ja`，不再支持 `--go`
- 导入后端译文：`python3 scripts/apply-translations.py --lang ja --file <jsonl>`；前端使用 `python3 webview/scripts/apply-translations.py --lang ja --file <jsonl>`。两端 JSONL 使用 `{"key":"中文原文","translation":"译文"}`，缺少 `translation` 字段时兼容旧 `ja`；显式空白译文跳过且不回退，非法类型或换行报错，只更新本端既有词典，不再提供 `--target`；后端 `gofmt` 失败时不写入且非零退出，前端保留英文注释与顺序
- 现有语言：`lang_zh_hans.go`（源语言，只登记标签）、`lang_en.go` + `lang_en_service.go`（英文，是完整集：其他语言的 key 都应出现在其中）、`lang_ja.go`（日文，词条基本完整，缺失的回落中文）、`lang_zh_hant_messages.go`（繁體，生成物）
- 后端繁體不手工翻译：在仓库根目录创建并激活 Python 虚拟环境（`python3 -m venv .venv`、`source .venv/bin/activate`），执行 `python3 -m pip install -r scripts/requirements.txt`，并安装 Go（需要 `gofmt`）；后端术语与上下文规则维护在 `scripts/locale_utils.py` 的 TERMS / RULES，执行 `python3 scripts/gen-zh-hant.py` 仅生成 `server/i18n/lang_zh_hant_messages.go`，加 `--check` 只读校验后端。前端使用自己的虚拟环境、`webview/scripts/requirements.txt` 和 `webview/scripts/gen-zh-hant.py`，仅生成/检查前端 `zh-Hant.ts`，无需 Go。修改规则或英文词典后只重新生成受影响的一端
- 语言协商顺序：`?lang=` 查询参数 → `Accept-Language` 请求头；`server/app/middleware.go` 的 `languageMiddleware` 通过 `i18n.Negotiate` 和 `i18n.WithLanguage` 写入请求 context，并追加 `Vary: Accept-Language`
- `server/app` 的响应文案统一经 `server/app/response.go` 调用 `translateResponse`，用 `i18n.TC` 按请求 context 翻译；原生 HTTP 网关用 `i18n.TR` 直接协商并翻译，不依赖 Gin 中间件
- 匹配时 `i18n.Translate(lang, 中文)`：源语言原样返回；其他语言查该语言词典，未命中返回原文，不会丢信息
- 通用提示在 `lang_en.go`，各模块返回给前端的提示在 `lang_en_service.go`；一次性文案可不登记（其他语言下保持中文）
- 新增或修改后端词条后，用 `python3 scripts/gen-zh-hant.py --check` 校验后端繁體是否与后端英文词典同步，并运行 `python3 scripts/check-go-locales.py --strict` 和 `python3 webview/scripts/check-locales.py --strict` 核对词条和占位符
- 匹配顺序：先按整条（含占位符模板）匹配，未命中再按 `": "` 分段逐段翻译，因此 `fmt.Errorf("...: %w")` 包装出的错误链与 `"xxx: %s"` 都能命中；登记时 `"xxx失败: %w"` 也可只写 `"xxx失败"`
- 含占位符的条目按模板匹配，字面量越长的模板越具体、优先命中；动词只支持 `%s`/`%d`/`%v`/`%w`/`%q`/`%T`，且译文的动词序列必须与中文原文一致，不使用索引动词（`%[1]s`）
- `server/gateway` 的 `success` / `fail`（原生 `http.Handler`）与 `server/app` 的 `respondSuccess` / `respondError` 是 JSON 响应的唯二出口，新增响应必须走它们，否则提示文案不会翻译
- 服务层（如直接输出 WebSocket 终端提示）用 `i18n.TC(ctx, "中文")`：`languageMiddleware` 已把语言写入请求的普通 context，服务方法传入请求 `ctx` 即可
- 浏览器的 WebSocket / EventSource 无法自定义请求头，前端通过 `?lang=` 查询参数携带界面语言（`service/client.ts` 的 `wsUrl`、`helper/log.ts`）；新增这类连接必须同样带上 `lang`
- `pkgs/` 的中文错误会经 `fmt.Errorf("...: %w")` 冒泡到响应，同样需要在英文词典里登记；新增文案后自行扫描 `server/` 与 `pkgs/` 里的 `errors.New` / `fmt.Errorf` / `respond*` / 路由 `Label` / `i18n.TC` / `i18n.TR`，确认英文词典都已覆盖
- 全角分隔符拼成的复合文案（如 `%w；回滚：%s`）不参与分段，英文下保留中文原文
- 响应 payload 里的枚举与名称（如计划任务脚本类型 `Label`）不在 message 上，由前端 `$t()` 翻译；后端只翻译 message

---

## 6) 前端专项规范（Webview）

前端代码位于 `webview/`，详细 Vue/Tailwind/CSS 组件库、状态管理、import 排序、暗黑模式和样式自检规范见 `webview/AGENTS.md`。

修改 `webview/` 时必须同时遵守本文件的通用规则和 `webview/AGENTS.md` 的前端专项规范。

---

## 7) 路由与导航

- `/overview` 概览；本机能力为 `/local/monitor`、`/local/process`、`/local/explorer`、`/local/shell`
- SSH：`/ssh/hosts`、`/ssh/credentials`、`/ssh/host/:id`
- APISIX：`/apisix/routes`、`/apisix/upstreams`、`/apisix/plugin-configs`、`/apisix/ssls`、`/apisix/consumers`、`/apisix/whitelist`
- Caddy：`/caddy/routes`、`/caddy/servers`、`/caddy/certs`、`/caddy/global`、`/caddy/basic-auth`、`/caddy/raw`
- Docker：`/docker/containers`、`/docker/images`、`/docker/networks`、`/docker/volumes`、`/docker/registries` 及对应详情页
- Swarm：`/swarm/nodes`、`/swarm/services`、`/swarm/tasks` 及对应详情/日志页
- 集中管控（仅 `center` 模式；节点管理入口依赖节点列表路由权限）：侧边栏二级菜单，`/node/access`（节点管理）单个列表页展示全部节点，通过 pending/active/revoked 状态区分待接入、已激活和已吊销；`/node/portmaps`（端口转发）展示全部节点的转发规则；`/node` 重定向到 `/node/access`；节点视角为页面路径 `/n/<节点ID>/`
- 系统模块：`/system/config`（父布局 + 5 个分组子路由 `/system/config/{service,auth,gateway,alert,integrations}`，默认跳转 `service`；侧边栏「系统配置」为折叠子菜单，项名与顺序来自 `webview/src/stores/config.ts` 的 `configGroups`，该常量同时定义分组与后端配置分区的映射）、`/system/audit/logs`；用户管理：`/account/members`；账户设置：`/account/password`、`/account/passkeys`、`/account/apikey`
- 计划任务：`/cron/jobs`；Compose：`/compose/marketplace`、`/compose/deploy`
- 折叠子菜单展开状态跟随当前路由（`@Watch` immediate）
- 侧边栏宽度 `w-16`（折叠）→ `w-64`（展开）
- 桌面端导航与内容分隔线由 `main` 的 `lg:border-l` 提供，侧边栏自身不设置右边框；主布局以 `min-h-dvh` 跟随浏览器地址栏变化，`pt-16` 避让全局 header，`main` 在纵向 flex 布局中填满剩余空间并随内容增长。需要占满内容区的终端、编辑器和应用市场页面使用 `h-[calc(100dvh-4rem)]`
- 移动端：遮罩 + 抽屉式（`-translate-x-full lg:translate-x-0`），`toggleMobileSidebar`/`closeMobileSidebar`/`openMobileSidebar`；窗口 ≥ 1024px 自动关闭

---

## 8) 服务初始化

启动顺序：`main → config.Init → run → app.StartApp`；`run` 按环境变量 `ISRVD_MODE` 选择 `server`（直接 `StartApp`）、`center`（先启动网关再 `StartApp`）或 `agent`（先启动隧道客户端再 `StartApp`），详见 `docs/multi-node.md`

可用性检查：由各 `service` 层的 `CheckAvailability(ctx)` 方法负责（`server/service/docker`、`server/service/swarm`、`server/service/apisix`、`server/service/caddy`、`server/service/compose`）。

服务初始化（`server/app/services.go` 的 `prepareServices`、`startServices`）：

- `prepareServices` 使用候选配置准备 Docker、Swarm、APISIX/Caddy 客户端，重载时在请求代际锁外探活；`startServices` 组装已选定的代际并启动后台任务
- `overviewSvc`、`configSvc`、`auditSvc`、`accountSvc`、`filerSvc`、`shellSvc`、`copilotSvc`：直接初始化
- `websshSvc`：初始化自己的主机/凭据存储，失败时标记不可用。每个 SFTP 请求独立建立连接并按请求上下文关闭
- `composeSvc`：根据 Docker 可用性可选初始化
- `cronSvc`：始终初始化，可选依赖 Docker 原生客户端（用于 DOCKER 类型任务）；代际切换时允许已受理的任务收尾
- `monitorCollector`：负责主机和容器采样。APISIX、Caddy 指标分别由 `service/monitor` 的 `ApisixMonitor`、`CaddyMonitor` 管理，独立于 Admin API 客户端，复用 JSONL 和 Prometheus 基础能力。三个采集器各自启动，在 reload/退出时停止。已配置地址且初始化失败的 Admin API 由重载循环定期探活
- `swarmMonitor`：`service/monitor.SwarmResourceMonitor` 只读取 `swarm.ReadLocalTasks` 的原始拓扑及容器历史，交给 `swarm.ResourceConverter` 做任务去重、资源投影和业务分桶。资源查询属于 `/monitor/swarm`，可用性取决于本地 Docker 引擎，Manager 与 Worker 均可访问；不重复采集容器 stats。

---

## 9) 安全基线（必须遵守）

1. 禁止硬编码密钥/密码/令牌
2. 配置查询必须从 `ConfigView` 的显式字段投影排除 JWT 和数据密钥、OIDC 客户端密钥、Copilot/API 密钥、APISIX Admin 密钥、Registry 密码和 Docker TLS 私钥（`docker.tls.key`），不得先序列化持久化配置再删字段；账户密码、TOTP secret、SSH 密码/私钥继续使用 `json:"-"`
3. 文件系统操作防目录遍历；解压防 Zip Slip
4. WebSocket 必须经过认证链路
5. 关键资源（内置角色等）前后端双重校验
6. SSH 密码/私钥加密落盘（`server/service/webssh/secret.go`，密钥由持久 `server.dataSecret` 派生，旧安装首次升级沿用原 JWT 密钥的加密材料）；节点 token 为 86 字符纯字母数字随机串，仅创建时返回，中控 `node-list.yml` 只保存 SHA-256 哈希，受管机从 `ISRVD_NODE_TOKEN` 读取

---

## 10) 质量门禁（提交前自检）

### 脚本命名、职责与调用链

命令入口使用动作名（`check-*`、`gen-*`、`apply-*`），辅助模块使用下划线（`locale_utils.py`）；成熟安装器 `isrvd-system.sh` / `isrvd-docker.sh` 保持名称与分发接口不变。Python 工具要求 3.10+，CI 使用 3.11。

| 位置 | 职责与调用来源 | 写入及依赖 |
| --- | --- | --- |
| `scripts/check-go-locales.py` | 后端 `LANG_FILES` 映射词典检查；Go CI、手工导出 JSONL | 标准库；`--strict` 有问题非零退出；不扫描业务源码 |
| `scripts/gen-zh-hant.py` | 后端繁体生成；Go CI 使用 `--check` | 默认写 Go 词典；`--check` 只读；本端 OpenCC、`gofmt` |
| `scripts/apply-translations.py` | 后端 JSONL 导入，手工调用 | 仅写本端可编辑既有词典；`gofmt` 失败不写入 |
| `scripts/locale_utils.py` | 上述入口的本地解析、协议、报告及规则 | 辅助模块，不是 CLI；生成器才需要 OpenCC |
| `scripts/check-locale-contract.py` | scripts CI 核对独立实现的基础语义 | 显式跨端只读例外；标准库、内存数据，不读业务词典 |
| `webview/scripts/check-locales.py` | 前端词典检查；npm `locales:check` / `locales:worklist`、前端 CI | 标准库；重定向 JSONL 必须用 `npm --silent run` 或直接 Python |
| `webview/scripts/gen-zh-hant.py` | 前端繁体生成；npm `locales:gen`、前端 CI | 默认只写 TS；`--check` 只读；本端 OpenCC，无 Go 依赖 |
| `webview/scripts/apply-translations.py` | 前端 JSONL 导入；npm `locales:apply` | 标准库；仅写本端可编辑既有词典 |
| `webview/scripts/locale_utils.py` | 前端入口及 API 契约检查的本地辅助模块 | 无后端运行依赖，不是 CLI |
| `webview/scripts/check-api-contract.py` | 前端 API 方法/路径及静态权限对照；前端 CI | 跨端只读例外，需要 OpenAPI 和 Go 路由源文件；不核验完整请求/响应 schema |
| `webview/scripts/format.py` | npm `format` / `format:check` 编排 Vue import、ESLint、类型检查 | 默认修复；`--dry-run` 全部只读且任一步失败非零退出；本地 Node 工具 |
| `webview/scripts/sort-imports.py` | `format.py` 调用的 Vue import 排序器 | 默认写入；`--check` / `--dry-run` 有差异返回 1；不处理普通 TS |
| `webview/scripts/review-style.py` | Vue 样式辅助检查及静态路由组件存在性；前端 CI | 只读；ERROR 返回 1，WARN 返回 0 并需人工确认 |
| `webview/scripts/fix-vue-tags.py` | 手工标签排版工具，不纳入自动格式化链 | 默认修改模板；`--check` / `--dry-run` 不写入，有差异返回 1 |
| `scripts/isrvd-system.sh` / `scripts/isrvd-docker.sh` | 安装、更新、卸载；系统版另支持下载；发布包与首页调用 | Bash、真实部署操作；仅 `--help` / 语法检查不部署 |

两份 `requirements.txt` 各供本端生成器安装依赖，不合并环境。Python 入口按自身文件定位工程，不依赖调用目录；`--file` 相对路径仍按调用者 cwd 解释。两端 CLI 不互调，只导入同目录 `locale_utils.py`；跨端契约检查按不同模块别名加载，禁止同名缓存串用。检查模式不改业务文件；要求连 Python 缓存也不落盘时使用 `python3 -B`。

调用链：`npm format` → `format.py` → 本地 Node ESLint/类型工具 + `sort-imports.py`；词典检查/导入/生成分别 → 本端 `locale_utils.py`，不反向依赖生成入口。`build.sh` 编排前端构建、OpenAPI 和后端打包，但不执行 Python 质量门禁；`develop.sh` / `develop.bat` 仅启动开发服务。发布工作流和 `.cnb.yml` 未绑定本质量门禁，不能把发布成功当成检查通过。

以下命令从仓库根目录执行；子 shell 避免连续 `cd webview` 改变后续命令目录：

```bash
go test ./...                                          # Go 全包编译并运行测试
go vet ./...                                           # Go 静态检查
python3 -B scripts/check-go-imports.py                  # 检查生产包 import 边界
python3 -B scripts/check-go-locales.py --strict
python3 -B scripts/gen-zh-hant.py --check
python3 -B scripts/check-locale-contract.py
(cd webview && npm run lint)                           # 前端类型检查 + ESLint
(cd webview && npm run format:check)                   # 只读，有差异或检查失败非零退出
python3 -B webview/scripts/check-api-contract.py
python3 -B webview/scripts/check-locales.py --strict
python3 -B webview/scripts/gen-zh-hant.py --check
python3 -B webview/scripts/review-style.py
(cd webview && npm run build)                          # 前端生产构建
sh -n build.sh
bash -n develop.sh
bash -n scripts/isrvd-system.sh
bash -n scripts/isrvd-docker.sh
git diff --check
```

`npm run format` 会直接修复 import/ESLint；仅在需要改写文件时使用。`review-style.py` 只有 ERROR 阻断，WARN 需人工确认。

- [ ] 编译通过；[ ] 无新增 lint 警告；[ ] 关键路径手动验证；[ ] 错误处理与日志符合规范；[ ] 未引入明文敏感信息；[ ] 相关文档已同步更新

Go 回归测试可随源码提交为 `*_test.go`，由 `go test ./...` 运行。临时验证脚本及其他 `*_test.*`、`*.test.*`、`*.spec.*` 文件放在仓库外，或在交付前清理。验证记录应区分编译检查与实际执行的行为测试。

`build.sh` 会根据最近两个版本标签生成 `RELEASE.md`；生成时过滤 `release...` 以及 GitHub 默认的 `Merge pull request #<n> from ...` 标题，再执行前端构建、OpenAPI 生成、跨平台 Go 编译和分发打包。

---

## 11) Git 约定

提交格式：`<type>(<module>): <subject>`（`feat`/`fix`/`refactor`/`style`/`docs`/`chore`），标题保持简短，详细说明放提交正文

分支：`master`（当前默认/生产）、`dev`（开发）、`feature/<name>`、`fix/<name>`

---

本规范适用于本仓库所有 AI 代理协作与代码改动。如与用户当次明确需求冲突，按"指令优先级"处理并在输出中说明取舍。
