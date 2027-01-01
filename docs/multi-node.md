# 集中管理（多服务器）

同一个 `isrvd` 二进制，通过环境变量 `ISRVD_MODE` 选择角色。部署参数不存入 YAML 或 etcd，也不由配置 API 管理；修改后重启生效：

| 模式 | 作用 |
|------|------|
| `server`（默认） | 单机 |
| `center` | 中控：提供 Web 界面、账号与权限，接收受管机接入，并把请求按节点转发 |
| `agent` | 受管机：不开放任何对外端口，主动连接中控，由中控转发来的请求在本机执行 |

```text
浏览器 ──> center ──┬── 页面、账号、权限、审计 ──> 本进程内的 isrvd
                    └── /n/<节点ID>/api/… ──隧道──> agent（本进程内的 isrvd）
                                                  ▲ 受管机主动出站，中控从不主动外连
```

各节点可共享 etcd 中的业务配置，角色与令牌由各自环境独立提供。

## 工作方式

- 中控首页使用 `/#/overview`；反向代理部署在子目录时保留末尾斜杠，例如 `/ops/isrvd/#/overview`。若误输 `/n#/overview` 仍能打开首页，前端会将地址栏修正为 `/#/overview`，保留查询参数和 Hash 路由，不刷新页面或新增历史记录。旧书签若已包含 `/nn/<节点ID>/`，请从中控重新选择节点并更新书签。
- 每个进程内部仍是完整的 isrvd：`center` 与 `agent` 模式下，isrvd 只监听 `127.0.0.1` 的随机端口。`center` 另起网关占用配置里的 `listenAddr` 作为对外入口；`agent` 不监听任何对外端口，`listenAddr` 不生效。
- 浏览器访问 `/n/<节点ID>/`，页面仍由中控提供；Docker、Swarm、Compose、文件、本机进程、Shell 终端、计划任务、APISIX、Caddy、系统概览与系统配置、SSH 与 SFTP 接口经隧道转发到该节点，包括流式日志、终端和文件上传下载。节点视角下的 SSH 主机与凭据保存在该节点上，连接从该节点的网络发起。
- 新建节点通过 `libgo` 的 `strutil.Rand(10)` 生成 10 位字母数字随机 ID（`0-9A-Za-z`，区分大小写，如 `aB3dE6gH9j`），保存时检查重复，碰撞最多重试 16 次，耗尽则创建失败；网关接受 10 位以上由字母、数字或横线组成的节点 ID（UUID 形式可用，8 位短 ID 无效）。节点 ID 不是认证凭据，接入仍使用独立的 token。
- 账号（含成员与权限）、节点管理和 AI 助手始终由中控自己处理，即使在 `/n/<节点ID>/` 下访问也一样。
- 节点视角只有 `GET /n/<节点ID>/api/overview/bootstrap` 聚合启动数据：读取中控身份和专属配置，只在已登录时探测所选受管机的业务服务。节点 ID 格式无效时，API 返回 JSON `404`，页面入口返回普通 `404`。
- 节点切换与节点管理**按需启用**：只有 `center` 模式（`/api/overview/bootstrap` 的 `probe.node` 为 `true`）且当前用户有 `GET /api/node/nodes` 权限时，才出现头部节点切换器；侧边栏「集中管控」（位于「用户管理」下方）仅在中控视角显示，包含「节点管理」（`#/node/access`）与「端口转发」（`#/node/portmaps`）。其他情况看不到任何节点界面，直接访问 `#/node` 会回到概览。
- 「资源概览」的「节点资源」将中控和已接入节点放在同一列表，显示在线状态、CPU 使用率及物理核和逻辑核数量、内存使用率及已用和总容量。选中卡片排在首位，并显示磁盘用量、容量和网络速率。宽屏时卡片横跨两列，占一行高度，只有一个节点时铺满。下方的趋势和服务指标随所选节点切换，各服务区块按该节点报告的能力和当前账号权限显示。其他在线节点每 15 秒刷新一次。该列表需要节点列表和主机监控两项路由权限。
- Caddy 路由、APISIX 路由和上游编辑器的 Host 选择框支持先选节点，再按网络名称和关键词筛选。每个容器只列一次，多网络容器可在任一所属网络下找到。切换节点时网络回到「全部」。节点同名时显示节点 ID，受管机视角可选择「中控」。Swarm 服务和 TCP 端口转发保留独立入口。
- 在 APISIX 上游编辑器中，每行可独立筛选节点和网络。删除一行后，其他行保留各自的筛选条件和已选目标。
- 网络筛选仅按归属缩小列表，不改变容器网络或网关的 DNS 解析。远程容器须接入双方网络 ID 相同的 Overlay 才能点选，其他容器可在「暂不可选的远程容器」中展开查看原因。节点数量包含暂不可选的容器，底部单独统计可选目标。同名容器会按所选实例回填端口，实际代理仍使用 Host 和端口，配置前请确认网关能唯一解析该名称。
- 「对照网关」用当前节点的运行中容器比对网络。编辑器将镜像名按点、下划线和连字符拆分，匹配 `caddy` 或 `apisix`，对 `isrvd` 镜像还会检查标签。优先预选向非回环地址发布 TCP 80 或 443 的第一个匹配容器，否则预选首个匹配容器，并标注「推测」。可改选其他容器或选「不指定」。这项选择仅在本次弹窗中有效，APISIX 多行上游共用同一对照对象，不会切换实际网关或写入路由配置。
- 对照网关同时接入多个网络时，分别位于不同网络的同名目标也会提示冲突。节点、网络和关键词筛选不会消除冲突提示。请使用网关能够唯一解析的名称，选中行只决定表单回填的地址和端口。
- 下拉列表保留同名冲突标记，选中目标后在 Host 输入框下方显示共同网络或风险。跨节点按共享 Overlay ID 比对。例如按 `devnet` 筛到同时接入 `ovnet` 的容器，网关可能只与它共享 `ovnet`。缺少网络信息、未发现共同网络或仅共享系统网络时，请从实际网关核对名称解析和端口。这里不发起连通性测试，不额外限制点选，也不对端口转发做容器网络判断。
- 在 Host 中直接按 Enter 确认原值时，保留已选实例和端口。明确改选另一个同名实例时，按新实例回填端口。改选未声明端口的目标时，端口留空供手动输入。清空 Host 会一起清空端口。Caddy 的选择框只同步上游地址第一行，清空后再选也保留后续各行。
- 多条 TCP 转发共用同一上游地址时，选择器按地址和端口一起回显对应的规则。只输入 IP 不会自动套用第一条转发的端口。可以点选具体规则回填监听端口，也可以在端口框中选择同地址的其他候选或手填端口。手填端口须为 1 到 65535 之间的十进制整数。这只影响上游表单，不会修改转发规则。
- 头部节点切换器、资源概览和节点管理均使用「中控」作为中控节点的名称。「集中管控 → 节点管理」将中控作为首项只读展示，不显示接入 URL；主机名取自现有主机监控接口，有值时显示在「中控」下方。系统和架构也取自该接口，版本取自现有版本接口，系统、架构或版本不可用时以 `-` 表示缺失信息。列表显示受管节点的创建时间；中控和缺少创建时间的节点显示 `-`。
- 切换节点是整页跳转到 `/n/<节点ID>/`，停留在当前功能页（带资源参数的详情页、从中控管理页切换时回到概览）。子节点视角下，「节点管理」「集中管控」「用户管理」只属于中控，隐藏且直接访问会回到概览；个人账户设置仍作用于中控，可继续使用；SSH、系统配置与操作审计作用于该节点自己的数据，其中「登录认证」分组、JWT 密钥与有效期、AI 助手、API 文档开关在节点上不生效，节点视角下隐藏，直接访问登录认证页会回到概览。
- 认证与权限复用中控的账户服务：网关在进程内验证凭据并检查路由权限。权限、密码或 JWT 密钥变更对新请求立即生效，已建立的长连接不逐条重新认证。应用未就绪或正在重载时，节点管理与转发返回 `502`，避免前端误判为登录过期；中控上游不可达时节点视角的启动数据同样返回 `502`。
- 请求带 `Upgrade: websocket` 或命中声明 `QueryToken` 的 `GET` 路由时可从 `?token=` 读取令牌；普通请求不要把令牌放进 URL。无论凭据来自哪里，仍须通过中控认证与路由权限校验。

## 部署

**受管机接入流程**：在「集中管控 → 节点管理」点击「接入节点」，填写备注并生成令牌（状态为「待接入」）。弹窗同时显示裸机和 Docker 安装命令；`ISRVD_CENTER_URL` 默认使用当前站点的来源地址，可改为受管机能访问的 HTTP(S) 中控地址。修改会同步更新两条命令，不会修改中控配置。保存仅在创建时显示的 token，点击所需命令标题行右侧的复制按钮，在受管机以 root 执行。受管机首次连接通过中控校验后，状态变为「在线」。

**token 规则**：创建节点时生成 86 位字母数字随机 token，无时效限制，`node-list.yml` 只保存其 SHA-256 哈希；状态 `pending`（待接入）→ `active`（已激活）→ `revoked`（已吊销）。吊销或删除立即使其失效并断开连接；JWT 密钥变更不影响 token；遗失 token 时删除节点重新创建。**同一 token 只允许一个在线或正在握手的客户端**，重复连接返回 `409`，不会顶替已有会话。

**受管机被中控拒绝时**（节点被吊销或删除，或中控数据被重置、恢复了旧备份），受管机每分钟重试并记录错误日志；中控数据恢复后自动重连，需重新接入时生成新 token 并重启受管机。

### 通道隔离与版本要求

受管机在同一中控地址主动建立三条常驻 WebSocket，各有独立 TCP 连接、复用会话、保活与并发预算。反向代理须同时放行 `/api/node/connect` 与 `/api/node/connect/data` 的 WebSocket 升级，保留 Authorization、X-Isrvd-Channel 和 X-Isrvd-Generation 请求头，禁止记录这些头的值。受管机无需增加入站端口。

| 通道 | 每节点并发上限 | 用途 |
|---|---:|---|
| control | 64 | 常规管理 API、版本、升级与状态。保活和内部协商独立于代理请求计数 |
| interactive | 16 | 文件管理、SFTP、终端、日志、历史记录、镜像构建和推拉、Compose 写操作、超过 1 MiB 或长度未知的请求体 |
| business | 128 | 已登记规则的 TCP 流及 UDP 来源会话，另受单规则上限约束 |

控制连接协商出 `channels-v1` 后下发临时会话标识。两条数据连接分别校验令牌、通道与会话标识，每类只接受一条。控制连接断开时关闭数据连接，数据连接断开时独立退避重连。任务中断后需重新发起，系统不自动重放写操作。HTTP 超限返回 429，数据通道不可用返回 503。业务超限时关闭新增 TCP 连接或丢弃新来源 UDP 数据报。

节点列表的 `channels` 按通道报告状态、最近检查时间（Unix 毫秒）、活动数及上限。attempts、rejected、errors 为本次控制会话的尝试、超限拒绝及传输异常计数，recoveryMs 为最近一次重连耗时。received、sent 按当前 WebSocket 累计字节，含复用协议开销。三条连接仍共享主机 CPU 与物理带宽，不能保证链路饱和时的延迟。每条流的最大接收窗口为 1 MiB，开流超时 10 秒，连接写超时 15 秒。

两端版本不一致时仅使用常规管理和节点升级，旧中控无法展示三通道状态。升级或回滚前应暂停文件任务和转发，等两端版本一致后再恢复。新中控对旧节点显示升级提示，保留规则但不通过控制连接传输数据。

在隔离环境执行以下命令。负载用例仅使用回环地址和合成数据，延迟线适用于本项目的本地基线环境。

```sh
go test -race ./server/cluster/...
go test -v ./server/cluster/gateway -run '^TestChannelIsolation$' -count=1
ISRVD_LOAD=1 go test -v ./server/cluster/gateway -run '^TestChannelLoad$' -count=3
ISRVD_SOAK=3m go test -race -v ./server/cluster/gateway -run '^TestChannelIsolation$' -count=1
```

**环境变量**：

| 环境变量 | 适用 | 说明 |
|----------|------|------|
| `ISRVD_MODE` | 全部 | `server`（默认）/ `center` / `agent` |
| `ISRVD_CENTER_URL` | agent，必填 | HTTP(S) 中控地址，不含路径、查询参数、片段或账号密码 |
| `ISRVD_NODE_TOKEN` | agent，必填 | 中控生成的 token，长度 64–96 且不含空白；仅从进程环境读取，不通过配置 API 返回或修改 |

`ISRVD_CONFIG` 指定配置文件或 etcd 位置。保存 token 的环境文件应限制权限为 `0600`，不要提交或公开。

**启动与安装示例**（受管机，安装脚本在 `install` 前导出同样的变量，如 `bash isrvd-docker.sh install`）：

```bash
export ISRVD_MODE=agent
export ISRVD_CENTER_URL=https://center.example.com
export ISRVD_NODE_TOKEN='<中控生成的 token>'
isrvd
```

**systemd**：`systemctl edit isrvd` 在 `[Service]` 中设置 `Environment="ISRVD_MODE=center"`（受管机另设 `ISRVD_CENTER_URL`、`ISRVD_NODE_TOKEN`），再执行 `systemctl daemon-reload` 与 `systemctl restart isrvd`。

**安装脚本**：系统服务使用 `/install/` 或本地 `isrvd-system.sh`，全容器化使用 `/install/?script=docker` 或本地 `isrvd-docker.sh`。在 `install` 前导出上述环境变量；默认角色为单机，系统服务写入仅 root 可读的 systemd drop-in（`installer.conf`），Docker 脚本传入容器环境。Docker 的 agent 模式不发布 8080（Caddy/APISIX 业务端口仍按镜像发布）。更新及卸载使用对应脚本，`update` 保留现有角色，不读取安装器环境来切换角色。

两种安装脚本均可用 `install --data PATH` 指定持久化数据根目录（默认 `/srv/isrvd`），例如 `bash isrvd-system.sh install --data /mnt/isrvd-data`。主配置为 `DATA/isrvd.yml`（0600）。安装器在启动兼容的部署时，把受管的 `DATA/conf/isrvd.yml` 迁到新路径，新服务验证成功后将旧文件归档为 `conf/isrvd.yml.migrated.*`。目录须为非根绝对路径、不能与安装目录重叠。`update` 恢复原有挂载，不接受用 `--data` 迁移已有数据；卸载保留数据目录与主配置。

Docker `update` 会临时保留旧容器（更名为 `isrvd-update-backup`），新容器通过启动检查后才删除旧容器；失败时恢复旧容器。更新中断遗留备份容器时需先处理再重试。

**Docker 手动运行**：提前准备完整的 `/srv/isrvd/isrvd.yml`，中控和受管机使用各自的数据目录：

```bash
# 中控（8080 为对外入口）
docker run -d --name isrvd-center -e ISRVD_MODE=center --network sdnet -p 8080:8080 \
  -v /srv/isrvd:/data -v /var/run/docker.sock:/var/run/docker.sock rehiy/isrvd:slim

# 受管机（不需要 -p）
docker run -d --name isrvd-agent --network sdnet \
  -e ISRVD_MODE=agent -e ISRVD_CENTER_URL=https://center.example.com \
  -e ISRVD_NODE_TOKEN="<中控生成的 token>" \
  -v /srv/isrvd:/data -v /var/run/docker.sock:/var/run/docker.sock rehiy/isrvd:slim
```

**数据位置**：中控的节点表存于 `node-list.yml`，与计划任务等业务数据一样位于 `rootDirectory`，使用 etcd 时随配置同步。受管机的 token 由环境变量提供，不写入主配置。

## 在中控检查和更新节点

进入中控的「集中管控 → 节点管理」。点击版本旁的更新图标只检查这一台，点击工具栏「节点更新」打开更新列表。检查只读，列表默认不勾选。待接入和已吊销的节点不参加检查，离线节点和无需更新的节点不能选中。单机和节点概览原有的升级操作仍只作用于当前机器。

1. 先选一台受管机试更新，或勾选多台目标版本相同的受管机。需要一起更新中控时，再勾选中控。
2. 核对机器、部署方式与目标版本。Docker 可用时按目标机的自身容器标记识别，使用该机的临时 docker-updater 容器，跳过 Swarm 管理的自身容器。更新器沿用官方镜像并挂载该机的 Docker socket，同一目标容器使用固定更新器名称，避免重复启动。若 Docker 不可用或未识别出自身容器，仅在确认确为二进制安装后才勾选该机器。容器列表查询失败时不切换到二进制升级。
3. 点击「更新所选节点」。浏览器在提交前会再次检查每台的版本和部署方式，按列表顺序逐台更新受管机。每台通过原节点路径重新读到目标版本后才继续。中控显示在列表顶部，但始终最后执行。中控重启时隧道会短暂断开，完成后刷新页面。
4. 保持本页打开。提交遇网络中断不会重发，单台提交后最多等待 5 分钟核验。失败、版本不符或超时会停止后续操作。更新期间可点击底部的「中止队列」，只更新一台时为「停止等待」。中止、离开或刷新页面不会撤销已提交的操作，也不会在后台更新后续机器。请先核实实际版本与服务日志，再重新检查。各机器独立升级，已完成的机器不会联动回滚。

沿用节点列表、查询版本、二进制升级及 Docker 列表和创建容器的现有路由授权与审计，详见[节点更新权限](references/node/nodes.md#节点更新)。更新列表不会为普通成员增加权限，也不会在离线节点重连时自动补发更新。

## 本地调试

`./develop.sh` 默认以 `ISRVD_MODE=center` 启动后端，可直接调试节点管理；`.local.yml` 仅保存业务配置。前端开发服务器（`3000`）同时代理 `/api/`、`/openapi/` 和 `/n/`。

另开终端用另一份配置（不同的 `rootDirectory`）可在本机调试受管机：

```bash
ISRVD_MODE=agent ISRVD_CENTER_URL=https://center.example.com ISRVD_NODE_TOKEN="<token>" ISRVD_CONFIG=./agent.yml go run ./server/cmd/server
```

`/n/<节点ID>/` 下的页面由后端内嵌的前端产物提供，修改前端后需执行 `npm run build` 才能在节点视角下看到变化。

## 端口转发（类似 frp）

在「集中管控 → 端口转发」点击「添加转发」，或调用 `PUT /api/node/{id}/portmap`，让中控在指定 IP 上监听端口，把 TCP/UDP 流量经隧道转发到节点侧任意 `host:port`（`host` 缺省为节点本机 `127.0.0.1`）。规则由中控管理并存入 `node-list.yml`，受管机无需额外配置。

```text
客户端 ──TCP/UDP──> center:20022 ──隧道流──> agent ──> 127.0.0.1:22
```

- 创建规则时填写监听端口（1–65535），监听 IP 留空时使用中控本机的 `127.0.0.1`。`127.0.0.1` 和 `::1` 仅监听回环，`0.0.0.0` 监听全部 IPv4 地址，`::` 监听全部 IPv6 地址。独立的 IPv4 和 IPv6 规则可以使用同一端口。
- 在管理台手动填写受管机进程能访问的目标 `host:port`；只填端口会补为 `127.0.0.1:端口`。例如，受管机以 systemd 服务运行时，可用 `127.0.0.1:18080` 访问发布到节点宿主机回环地址的容器端口；只有受管机进程能解析容器名并连接该端口时，才可填容器名。
- 旧版全局 `portmap` 配置可删除。已保存的规则若缺少监听地址，中控不会恢复监听，并记录告警。请核对后重新添加仍需启用的规则。
- 管理台提交时携带 `expected_portmaps`（刚读到的规则数组），与当前规则不一致时返回 `409`，不改动监听。旧 API 客户端可省略此字段，沿用整体替换行为。
- 协议、监听地址和端口的组合在中控唯一。同地址族的通配地址与同协议同端口的具体地址冲突。保存前先绑定新端口，保存成功后才转发新监听上的流量。保存失败时保留原规则。中控重启后自动恢复监听，无法绑定的端口会记录告警。
- 监听与节点是否在线无关：离线时连接被立即关闭，上线后自动恢复；规则变更、节点吊销或删除时，对应监听与已建立的连接立即断开。
- 转发流只走独立的业务连接，HTTP 请求不能进入该连接；UDP 按「2 字节长度 + 数据报」分帧。协商成功且受管机 `features` 不含 `portmap` 时，保存规则会被拒绝（清空规则不受限）；节点离线或无法协商时放行。
- **转发的连接不经过 isrvd 的认证、权限与审计，鉴权完全由目标应用负责**。该权限等同于访问节点网络内任意地址，请仅授予创始人，且勿转发无认证的服务。目标应用看到的来源地址是受管机本机。
- 并发上限：每条 TCP 规则 512 个连接，每条 UDP 规则 256 个来源（空闲 60 秒回收）。
- Docker 部署：将中控规则的监听 IP 设为 `0.0.0.0`，并把需要从宿主机访问的容器端口交给 Docker 发布。手动部署使用 `-p`，安装脚本支持在 `install` 或 `update` 时传入多个 `--publish`，例如 `--publish 20022:20022 --publish 25353:25353/udp`。更新默认保留现有额外端口映射。`update --publish` 可指定全部额外映射，`update --clear-publish` 可清空额外映射，两种选项互斥。内置的 Web 和网关端口继续发布。受管机在容器内时，`127.0.0.1` 指向容器自身，访问宿主机服务请使用宿主机地址或 host 网络。

## 权限与边界

- **节点管理和业务操作按路由权限授权，创始人默认拥有全部权限。** 节点管理权限在 `GET /account/routes` 中以 `node` 模块列出。转发请求先按中控成员的业务权限检查（去掉 `/n/<节点ID>` 前缀，如 `GET /api/docker/containers`），再以受管机本地服务令牌执行；未授权返回 `403`。业务权限对所有节点生效，不按节点单独授权；节点列表权限只允许发现与切换节点。
- 受管机用**用户名排序后的第一个创始人**签发访问令牌，文件管理与终端使用其家目录。受管机不能启用代理 Header 登录（`tha.enabled`），否则启动失败、保存配置返回 `400`。受管机没有创始人时节点仍可上线，但无法签发本机令牌，转发请求返回 `502` 且不会访问本机 API。
- 中控允许代理 Header 登录（`center + tha.enabled`）：网关按连接对端 IP 和 `tha.trustedCIDRs` 校验身份头，不采信转发头，可信代理必须覆盖客户端传入的身份头；中控的私有回环服务只接收网关写入的内部身份，外部同名头会先被删除。普通成员仍不能管理节点，用户身份不下发给受管机。
- 受管机转发 WebSocket 时没有 `Origin`，`agent` 模式放行空 `Origin`；跨站来源已由中控网关按 `allowedOrigins` 校验（未配置时仅允许同源）。
- 网关转发前剥离 `Authorization`、`Cookie`、`token` 查询参数、THA 身份头与内部网关身份头；受管机侧再换成本机令牌。
- 节点管理操作、节点上的写操作与 WebSocket 都记入中控审计页面：复用对应业务路由的审计声明（默认审计写操作和 WebSocket，WebSocket 在会话结束时记录，只有实际完成 `101` 握手才记为成功），操作人是中控登录用户，URI 带 `/n/<节点ID>/` 前缀，请求体脱敏。受管机本机审计中同一操作记录为其本地创始人。
- 审计与 token 认证失败限流统一使用连接对端 IP，不采信 `X-Forwarded-For` 或 `X-Real-IP`；转发到中控内部服务时重新生成来源 IP 头。因此中控上游与受管机本机审计只记录回环或隧道来源，真实客户端 IP 以网关审计为准；部署在反向代理后，审计记录代理 IP，同一代理后的客户端共享限流额度。
- AI 助手在节点页面下仍作用于中控本机。
- 配置重载后，`allowedOrigins` 对中控即时生效。部署环境变量、`listenAddr` 和 `rootDirectory` 需重启；中控启动时读取该目录对应的节点表并恢复端口转发监听。
- **节点离线告警**：开关仅在中控本机视角的「系统配置 → 告警通知」中显示。开启 `notify.events.nodeEnabled` 并配置 Webhook 后，每 30 秒检查已激活节点的隧道在线状态，持续离线约 90–120 秒时告警，重连后发一次恢复通知。待接入、吊销与删除节点不触发；中控重启会重建告警观察基线，不保留历史故障状态。节点告警使用现有 Webhook 模板，不新开端口或增加 Agent 协议字段。
- 中控为单实例设计；重启时节点短暂断开，受管机自动重连：指数退避每次翻倍，上限 60 秒，等待取 [d/2, d] 的随机值，连接稳定超过 30 秒后重置；被拒绝（401/403）时每 60 秒重试。
- 兼容性以能力协商为准，**不要求版本号一致**。中控连接后读取受管机隧道内的 `GET /agent/info`（返回 `mode`、`version`、`hostname`、`os`、`arch`、`features`）：基础 HTTP 转发始终放行，未提供该接口或协商失败时同样放行。可选功能（如端口转发）按 `features` 逐项判断，缺失时仅该功能不可用，节点列表以图标标出「部分功能不可用」。

## 网关接口

以下接口由 `center` 网关提供（不在 isrvd 的 HTTP handler 注册表和 OpenAPI 目录中；成员权限列表会列出节点管理接口）。响应格式同 isrvd：`{"success":bool,"message":string,"payload":any}`。请求与响应字段见 [受管节点](references/node/nodes.md)。

| 方法与路径 | 认证 | 说明 |
|------------|------|------|
| `GET /api/node/nodes` | 路由权限 | 节点列表 |
| `POST /api/node` | 路由权限 | 创建待接入节点，body `{"name":"…"}`；仅本次响应包含 `token` |
| `PUT /api/node/{id}` | 路由权限 | 重命名，body `{"name":"…"}`（1–64 个字符） |
| `POST /api/node/{id}/revoke` | 路由权限 | 吊销：令牌立即失效并断开连接，需删除后用新令牌重新接入 |
| `DELETE /api/node/{id}` | 路由权限 | 删除并断开连接 |
| `PUT /api/node/{id}/portmap` | 路由权限 | 整体替换节点的端口转发规则，见「端口转发」 |
| `GET /api/node/connect` | 节点令牌 | 受管机建立 WebSocket 隧道，首次连接激活待接入令牌；令牌只经 `Authorization: Bearer` 头传递，带 `Origin` 的请求被拒绝 |
| `GET /api/node/connect/data` | 节点令牌与当前会话标识 | 接入交互文件或业务转发 WebSocket，不激活节点 |
| `/n/{id}/…` | 路由权限 | 以某个节点的视角访问 |

## 代码职责与文件组织

`server/cluster/` 的根包装配中控和受管机。`gateway` 把节点管理请求交给 `node`，`agent` 负责受管机侧，双方通过 `tunnel` 共享协议。

`server/cluster/node/`：

| 文件 | 职责 |
|------|------|
| `node.go` | `Node` 持久化实体、`NodeInfo` 响应、创建/重命名请求及校验 |
| `service.go` | 服务生命周期；节点创建（含 token 生成）/查询/重命名/吊销/删除 |
| `store.go` | `node-list.yml` 的读取、并发修改和提交 |
| `auth.go` | 握手认证与限流、token 哈希比较、握手预占释放；认证、吊销、删除共用服务锁 |
| `session.go` | 会话登记/释放、在线状态投影、隧道传输、延迟采样与协议协商 |
| `portmap.go` | 端口转发规则模型与校验 |
| `portmap_rules.go` | 中控侧规则提交、失败回滚和恢复持久化规则 |
| `portmap_listener.go` | 中控侧套接字绑定、监听生命周期与 TCP/UDP 转发 |
| `proxy.go` | 经隧道转发节点业务请求，网关在转发前剥离用户凭据 |

- `server/cluster/agent/` 的 `client.go` 连接中控、自动重连并分流，`proxy.go` 代理本机 API 并上报能力，`portmap.go` 连接转发目标。
- `server/cluster/tunnel/` 提供接入路径、能力协商类型、端口转发头、UDP 分帧和 TCP 中继。
- `server/config/cluster.go` 读取并校验部署环境变量，是运行模式常量 `ModeServer`、`ModeCenter`、`ModeAgent` 的唯一来源。端口转发规则按节点保存，由 `server/cluster/node/portmap.go` 校验。
- `server/cmd/server/main.go` 根据模式启动单机应用，或调用 `server/cluster/` 的 `RunCenter`（`center.go`）、`RunAgent`（`agent.go`）。中控装配节点服务和告警，向 `server/app` 提供节点权限元数据；本机不注册节点 API。网关匹配规范路由键，再调用本机实例的认证、启动数据和审计入口；账户身份头规则仍在 `server/service/account/gateway.go`。公网网关意外停止时，中控结束本机服务并返回错误。
- `server/cluster/gateway/`：`gateway.go` 装配与路由，`permission.go` 声明节点管理路由及账户权限目录，`node.go` 处理节点管理和 WebSocket 接入，`proxy.go` 节点视角的请求分流与转发（转发前剥离用户凭据），`bootstrap.go` 节点视角的启动数据聚合，`middleware.go` 复用认证/权限/审计，并通过 `Options` 注入的 `TrustIdentity`、`CredentialHeaders` 清理与重建身份头、剥离凭据头，`response.go` 统一 JSON 输出。
- 前端（`webview/src/`）：`views/node/nodes.vue`（节点管理）、`views/node/portmaps.vue`（端口转发）、`views/node/widget/`（`node-actions`、`node-create-modal`、`node-edit-modal`、`node-upgrade-modal`、`portmap-actions`、`node-portmap-modal`）、`helper/node.ts`、`helper/upgrade.ts`、`helper/portmap.ts`、`component/node-switcher.vue`、`stores/node.ts`（节点列表的唯一来源，含并发合并的 `load` 与共享轮询 `poll`，切换器、节点管理与端口转发页共用）。后端按节点整体替换规则，`portmapPatch` 在每次增删改前先读取最新规则列表，避免覆盖他人修改。
