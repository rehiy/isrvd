# 路由权限参考

权限基于路由进行细粒度控制。默认的 `AccessPerm` 路由要求成员持有对应的完整路由权限，Founder 不受此限制；`AccessAuth` 路由只要登录即可访问，`AccessAnon` 路由允许匿名访问。

**权限格式**：`<METHOD> /api/<模块>/<路由>`（如 `GET /api/docker/containers`、`POST /api/compose/docker`）

旧 `/api/ssh/*` 和 `/api/sftp/*` 权限条目不自动扩展到新远程管理路由；升级后按需重新授予 `/api/remote/*` 的对应权限。

**前端权限判断**：使用 `portal.hasPerm('<METHOD> /api/<路由>')` 控制按钮/操作的显示

> 留空 = 无 `AccessPerm` 路由权限；具体可用路由可在登录后通过 `GET /api/account/routes` 获取。下表列出主要权限点示例。
>
> 集中管理的节点接口由中控网关提供。中控模式下，节点管理权限会列入 `/account/routes`，可授予普通成员；`/n/<节点ID>/api/...` 转发请求按去掉节点前缀后的业务路由权限检查。权限对所有节点生效，节点列表权限不授予业务操作权限，当前不支持按节点 ID 分配权限。

中控的节点接入接口使用独立认证，不属于成员权限目录，也不接受查询参数令牌。

| WebSocket 入口 | 认证条件 |
|---|---|
| `GET /api/node/connect` | 控制连接校验节点 Bearer 令牌，可激活节点；数据连接另需当前控制会话标识和受支持的通道类型，且节点已激活 |

## 无需权限点的路由

无需分配权限点，也不受服务可用性检查影响；仍会出现在 `GET /api/account/routes` 返回的路由元信息中（成员编辑页自动勾选且不可取消）。

| 级别 | 路由 |
| ------ | ------ |
| 匿名（`AccessAnon`） | `GET /api/overview/bootstrap`、`POST /api/account/login`、`POST /api/account/passkey/login/begin`、`POST /api/account/passkey/login/finish`、`GET /api/account/oidc/login`、`GET /api/account/oidc/callback`、`POST /api/account/oidc/exchange` |
| 登录即可（`AccessAuth`） | `PUT /api/account/password`、`GET /api/account/routes`、`GET /api/copilot/catalog`、`GET /api/cron/types` |

可用 `?token=` 认证的路由：WebSocket 升级请求，以及声明了 `QueryToken` 的 `GET` 路由（`/api/filer/download`、`/api/docker/container/:id/logs`、`/api/docker/container/:id/file/download`、`/api/swarm/service/:id/logs`、`/api/remote/sftp/:id/download`、`/api/remote/ssh/:id`、`/api/remote/rdp/:id`、`/api/remote/vnc/:id`）；其余请求必须使用 `Authorization` 头。凭据通过认证后，仍需持有相应的路由权限。

## 权限点参考

| 模块 | 路由权限点示例 | 说明 |
| ------ | --------------- | ------ |
| `node` | `GET /api/node/nodes` | 节点列表与切换入口 |
| `node` | `POST /api/node` | 创建节点并生成 token（仅创建时返回） |
| `node` | `PUT /api/node/:id` | 重命名节点 |
| `node` | `POST /api/node/:id/revoke` | 吊销节点 |
| `node` | `DELETE /api/node/:id` | 删除节点 |
| `node` | `PUT /api/node/:id/portmap` | 配置节点端口转发（等同于访问节点网络内任意地址，且转发连接不经 isrvd 认证，建议仅创始人） |
| `overview` | `GET /api/overview/version` | 系统概览（版本信息） |
| `monitor` | `GET /api/monitor/host` | 主机实时数据与历史 |
| `monitor` | `GET /api/monitor/container` | 单容器实时数据与历史 |
| `monitor` | `GET /api/monitor/containers` | 容器后台样本；另需 `GET /api/docker/containers` |
| `overview` | `POST /api/overview/upgrade` | 系统概览（在线升级） |
| `system` | `GET /api/system/config` | 系统设置（获取配置） |
| `system` | `PUT /api/system/config` | 系统设置（保存配置） |
| `system` | `GET /api/system/audit/logs` | 系统设置（审计日志） |
| `account` | `GET /api/account/members` | 成员管理（列出） |
| `account` | `POST /api/account/member` | 成员管理（创建） |
| `account` | `PUT /api/account/member/:username` | 成员管理（更新） |
| `account` | `DELETE /api/account/member/:username` | 成员管理（删除） |
| `account` | `POST /api/account/token` | 成员管理（创建 API 令牌） |
| `account` | `GET /api/account/2fa/status` | 二次验证（查询状态） |
| `account` | `POST /api/account/2fa/totp/begin` | 二次验证（开始绑定 TOTP） |
| `account` | `POST /api/account/2fa/totp/enable` | 二次验证（启用 TOTP） |
| `account` | `POST /api/account/2fa/totp/disable` | 二次验证（禁用 TOTP） |
| `account` | `POST /api/account/passkey/register/begin` | Passkey（开始绑定） |
| `account` | `POST /api/account/passkey/register/finish` | Passkey（完成绑定） |
| `account` | `GET /api/account/passkey/credentials` | Passkey（查询凭证列表） |
| `account` | `PUT /api/account/passkey/credential/:id` | Passkey（重命名凭证） |
| `account` | `DELETE /api/account/passkey/credential/:id` | Passkey（删除凭证） |
| `filer` | `GET /api/filer/files` | 文件管理（列出） |
| `filer` | `GET /api/filer/file` | 文件管理（读取） |
| `filer` | `POST /api/filer/file` | 文件管理（创建文件） |
| `filer` | `PUT /api/filer/file` | 文件管理（修改） |
| `filer` | `DELETE /api/filer/file` | 文件管理（删除） |
| `filer` | `POST /api/filer/dir` | 文件管理（创建目录） |
| `filer` | `POST /api/filer/upload` | 文件管理（上传） |
| `filer` | `POST /api/filer/rename` | 文件管理（重命名/移动，后端校验目标路径边界） |
| `filer` | `PUT /api/filer/chmod` | 文件管理（修改权限） |
| `filer` | `POST /api/filer/zip` | 文件管理（压缩） |
| `filer` | `POST /api/filer/unzip` | 文件管理（解压） |
| `shell` | `GET /api/shell` | Web 终端 |
| `local` | `GET /api/local/processes` | 本机进程（列出进程） |
| `local` | `POST /api/local/process/:pid/kill` | 本机进程（终止进程） |
| `remote` | `GET /api/remote/hosts` | 远程管理（列出主机） |
| `remote` | `GET /api/remote/credentials` | 远程管理（列出凭据） |
| `remote` | `POST /api/remote/host` | 远程管理（添加主机） |
| `remote` | `GET /api/remote/rdp/:id` | 打开已配置的 RDP 桌面 |
| `remote` | `GET /api/remote/vnc/:id` | 打开已配置的 VNC 桌面 |
| `remote` | `GET /api/remote/ssh/:id` | SSH 远程管理（连接终端） |
| `remote` | `GET /api/remote/sftp/:id/ls` | SSH 远程管理（SFTP 列出目录） |
| `copilot` | `POST /api/copilot/agui` | AI 助手（AG-UI 协议对话） |
| `cron` | `GET /api/cron/jobs` | 计划任务（列出） |
| `monitor` | `GET /api/monitor/apisix` | APISIX 最新监控采样与历史（独立于管理与指标出口权限） |
| `monitor` | `GET /api/monitor/caddy` | Caddy 最新监控采样与历史（独立于管理与指标出口权限） |
| `monitor` | `GET /api/monitor/swarm` | 当前 Docker 引擎的 Swarm 服务资源采样与历史（Manager 和 Worker）。概览还需 Swarm 信息和任务列表权限。 |
| `metrics` | `GET /api/metrics/apisix` | 指标（APISIX 指标出口） |
| `metrics` | `GET /api/metrics/caddy` | 指标（Caddy 指标出口） |
| `metrics` | `GET /api/metrics/host` | 指标（本机监控指标出口） |
| `metrics` | `GET /api/metrics/containers` | 指标（容器监控指标出口） |
| `metrics` | `GET /api/metrics/status` | 指标（本机、容器及网关状态） |
| `cron` | `POST /api/cron/jobs` | 计划任务（创建） |
| `cron` | `POST /api/cron/jobs/:id/run` | 计划任务（立即执行） |
| `cron` | `GET /api/cron/jobs/:id/logs` | 计划任务（查看日志） |
| `apisix` | `PUT /api/apisix/metrics` | APISIX 管理（开启/关闭指标） |
| `apisix` | `GET /api/apisix/routes` | APISIX 管理（路由列出） |
| `apisix` | `GET /api/apisix/consumers` | APISIX 管理（消费者列出） |
| `apisix` | `GET /api/apisix/consumer/:username/key` | 读取消费者完整 key-auth Token；须单独勾选、禁止缓存、强制审计 |
| `apisix` | `PUT /api/apisix/consumer/:username/key` | 签发/更新 key-auth Token；须单独勾选并同时持有上述 GET 权限 |
| `apisix` | `GET /api/apisix/upstreams` | APISIX 管理（上游列出） |
| `apisix` | `GET /api/apisix/ssls` | APISIX 管理（证书列出） |
| `apisix` | `GET /api/apisix/plugin-configs` | APISIX 管理（插件配置列出） |
| `apisix` | `GET /api/apisix/whitelist` | APISIX 管理（访问授权列出） |
| `docker` | `GET /api/docker/info` | Docker 管理（服务信息） |
| `docker` | `GET /api/docker/containers` | Docker 管理（容器列出） |
| `docker` | `GET /api/docker/container/:id/logs` | 容器日志（JSON 快照和 SSE 实时日志共用；仅有模块或列表权限不够） |
| `docker` | `GET /api/docker/images` | Docker 管理（镜像列出） |
| `docker` | `GET /api/docker/networks` | Docker 管理（网络列出） |
| `docker` | `GET /api/docker/volumes` | Docker 管理（卷列出） |
| `docker` | `GET /api/docker/registries` | Docker 管理（镜像仓库列出） |
| `swarm` | `GET /api/swarm/info` | Swarm 管理（集群信息） |
| `swarm` | `GET /api/swarm/nodes` | Swarm 管理（节点列出） |
| `swarm` | `PUT /api/swarm/node/:id/labels` | Swarm 管理（添加、修改、删除节点标签，可能触发服务重新调度） |
| `swarm` | `GET /api/swarm/node/:id/services` | Swarm 管理（节点运行服务及本节点副本数） |
| `swarm` | `GET /api/swarm/services` | Swarm 管理（服务列出） |
| `swarm` | `GET /api/swarm/service/:id/logs` | 服务日志（JSON 快照和 SSE 实时日志共用；仅有模块或详情权限不够） |
| `swarm` | `GET /api/swarm/tasks` | Swarm 管理（任务列出） |
| `compose` | `GET /api/compose/docker/:name` | Compose 管理（读取配置） |
| `compose` | `POST /api/compose/docker` | Compose 管理（部署） |
| `compose` | `PUT /api/compose/docker/:name` | Compose 管理（重部署） |
| `compose` | `GET /api/compose/swarm/:name` | Compose 管理（读取配置） |
| `compose` | `POST /api/compose/swarm` | Compose 管理（部署） |
| `compose` | `PUT /api/compose/swarm/:name` | Compose 管理（重部署） |
| `caddy` | `GET /api/caddy/info` | Caddy 管理（概览） |
| `caddy` | `GET /api/caddy/config` | Caddy 管理（读取原始配置） |
| `caddy` | `POST /api/caddy/config` | Caddy 管理（整体替换配置） |
| `caddy` | `GET /api/caddy/global` | Caddy 管理（读取全局选项） |
| `caddy` | `PUT /api/caddy/global` | Caddy 管理（更新全局选项） |
| `caddy` | `PUT /api/caddy/metrics` | Caddy 管理（开启/关闭指标） |
| `caddy` | `GET /api/caddy/routes` | Caddy 管理（路由列出） |
| `caddy` | `PUT /api/caddy/route/:index/position` | Caddy 管理（调整路由执行顺序） |
| `caddy` | `GET /api/caddy/servers` | Caddy 管理（HTTP 服务列出） |
| `caddy` | `GET /api/caddy/basic-auth` | Caddy 管理（Basic Auth 路由列出） |
| `caddy` | `GET /api/caddy/certs` | Caddy 管理（证书列出） |
| `caddy` | `POST /api/caddy/cert` | Caddy 管理（创建证书） |
| `caddy` | `PUT /api/caddy/cert/:key` | Caddy 管理（更新证书） |
| `caddy` | `DELETE /api/caddy/cert/:key` | Caddy 管理（删除证书） |
