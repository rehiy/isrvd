# 远程主机管理 API

> 远程管理模块支持通过浏览器直接连接 SSH、RDP 或 VNC 主机，提供可复用认证凭据管理、主机配置管理（支持凭据复用、密码和私钥认证）和 WebSocket 终端会话。
> 主机配置独立存储于 `{rootDirectory}/remote-host.yml`，认证凭据独立存储于 `{rootDirectory}/remote-cred.yml`，均不写入主配置文件；配置位于 etcd 时使用 `<配置 key>/<文件名>`，key 缺失时自动导入本地同名文件。
> `password`、`privateKey` 加密落盘，密钥由 `server.dataSecret` 派生。务必备份配置中的 `dataSecret`，不要手动删除或重置，否则已有密文无法解密，远程管理服务可能无法初始化。
>
> 存储文件名与密钥派生标识保持不变，以便升级后继续读取现有凭据和主机配置。
> 路由统一为 `/api/remote/*`，旧 SSH/SFTP API 路径不再注册；非 Founder 成员升级后需重新授予对应路由权限。
>
> 权限按路由 `METHOD /api/path` 逐条授予（创始人不受限）。

保存前会检查持久化内容是否与加载基线一致，变化时拒绝覆盖，需重载服务后重试，详见[保存一致性](../system/config.md#保存一致性)。

主机与凭据是两个独立文档；引用检查仅保证同一服务实例内的绑定与删除串行，不提供跨文档、跨实例事务。共享后端时须采用单写实例，不能依赖每份文档的 CAS 保证多副本写入下的引用完整性。

> ⚠️ SSH 连接时不校验服务端主机密钥（`InsecureIgnoreHostKey`），存在中间人风险，请仅在可信网络使用。

---

## 认证凭据管理

### 查询凭据列表

```bash
isrvd_get "/remote/credentials"
```

**响应字段：**

| 字段 | 类型 | 说明 |
|------|------|------|
| `id` | string | 凭据 ID（只读） |
| `name` | string | 凭据名称 |
| `description` | string | 描述 |
| `protocol` | string | 凭据类型，省略时为 SSH，创建后不可切换 |
| `domain` | string | Windows 域，仅 RDP 可用 |
| `user` | string | 登录用户名 |
| `authType` | string | 认证方式（只读）：`"password"` \| `"privateKey"`；未设置认证时不返回该字段 |

> `password` 和 `privateKey` 为敏感字段，不在响应中返回。
>
> 添加/更新凭据时：`name` 必填，SSH 和 RDP 的 `user` 必填；新建 RDP 和 VNC 凭据必须提供密码，不接受私钥。VNC 凭据不使用用户名或域，密码最长 8 字节。SSH 凭据填了 `privateKey` 会清空 `password`，只填 `password` 会清空 `privateKey`；更新时两者都留空则保留原值。添加、更新返回凭据对象（字段同上）。
>
> 同实例内删除被主机引用的凭据返回 409，不级联删除主机；先解除主机绑定，再删除凭据。

### 获取凭据详情

```bash
isrvd_get "/remote/credential/<ID>"
```

凭据不存在返回 404（更新、删除不存在返回 400）。

### 添加凭据

```bash
isrvd_post "/remote/credential" '{
  "name": "生产环境 root",
  "description": "生产环境通用 root 凭据",
  "user": "root",
  "password": "your-password",
  "privateKey": ""
}'
```

### 更新凭据

```bash
isrvd_put "/remote/credential/<ID>" '{
  "name": "生产环境 root",
  "description": "更新后的描述",
  "user": "root",
  "password": "new-password",
  "privateKey": ""
}'
```

### 删除凭据

```bash
isrvd_delete "/remote/credential/<ID>"
```

凭据仍被主机使用时返回 409。先解除主机绑定，再删除凭据。

---

## 主机管理

### 查询主机列表

```bash
isrvd_get "/remote/hosts"
```

**响应字段：**

| 字段 | 类型 | 说明 |
|------|------|------|
| `id` | string | 主机 ID（只读） |
| `name` | string | 主机名称 |
| `addr` | string | 地址（`host` 或 `host:port`；默认端口为 SSH 22、RDP 3389、VNC 5900） |
| `credentialId` | string | 绑定的认证凭据 ID（可选） |
| `credentialName` | string | 绑定的认证凭据名称（只读，可选） |
| `domain` | string | RDP 独立认证时使用的域（可选） |
| `user` | string | 独立认证用户名；SSH 绑定凭据时为保存时复制的用户名快照，实际连接以凭据当前的 `user` 为准 |
| `description` | string | 描述 |

---

### 获取主机详情

```bash
isrvd_get "/remote/host/<ID>"
```

---

### 添加主机

```bash
# 复用已保存凭据
isrvd_post "/remote/host" '{
  "name": "生产服务器",
  "addr": "192.168.1.100:22",
  "credentialId": "<CREDENTIAL_ID>",
  "description": "生产环境主服务器"
}'

# 手动密码认证
isrvd_post "/remote/host" '{
  "name": "生产服务器",
  "addr": "192.168.1.100:22",
  "user": "root",
  "password": "your-password",
  "description": "生产环境主服务器"
}'

# 手动私钥认证
isrvd_post "/remote/host" '{
  "name": "开发服务器",
  "addr": "dev.example.com",
  "user": "ubuntu",
  "privateKey": "-----BEGIN PRIVATE KEY-----\n...\n-----END PRIVATE KEY-----",
  "description": "开发环境"
}'
```

**请求字段：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `name` | string | ✓ | 主机名称 |
| `addr` | string | ✓ | 地址（`host` 或 `host:port`） |
| `credentialId` | string | | 绑定的认证凭据 ID；设置后校验凭据存在并清空主机上的密码和私钥 |
| `domain` | string | | RDP 独立认证时使用的域 |
| `user` | string | | 用户名；`credentialId` 为空时使用，RDP 必填 |
| `password` | string | | 密码；RDP 和 VNC 独立认证新建时必填，SSH 与 `privateKey` 二选一 |
| `privateKey` | string | | SSH 私钥内容（PEM 格式）；`credentialId` 为空时优先于密码 |
| `description` | string | | 描述 |

---

### 更新主机

```bash
isrvd_put "/remote/host/<ID>" '{
  "name": "生产服务器",
  "addr": "192.168.1.100:22",
  "user": "root",
  "description": "已更新描述"
}'
```

> **注意**：`credentialId` 不为空时，主机通过对应凭据认证；`credentialId` 为空时使用手动认证信息。手动认证模式下，`password` 和 `privateKey` 为空时保留原值，无需每次都传入敏感信息。

---

### 删除主机

```bash
isrvd_delete "/remote/host/<ID>"
```

---

## SSH 终端

浏览器终端的复制、粘贴与中断快捷键见 [Shell 终端说明](../shell.md#浏览器复制与粘贴)。

通过 WebSocket 连接到指定主机的 SSH 终端：

```
GET /api/remote/ssh/<ID>  (WebSocket, 支持 ?token= 查询参数)
```

```bash
# 示例：使用 wscat 连接（需先获取 token）
isrvd_login "$API_ROOT" "$ISRVD_USERNAME" "$ISRVD_PASSWORD"
TOKEN="$ISRVD_TOKEN"
wscat -c "ws://<HOST>/api/remote/ssh/<ID>?token=$TOKEN"
```

> 终端 WSS 连接内置约 25s 保活心跳。
> 窗口尺寸变化时发送 resize 控制帧 `\u0000isrvd:resize:<cols>:<rows>`（范围同 [Shell](../shell.md)），服务端同步远程 PTY 尺寸。
> 主机不存在时通过 WebSocket 文本帧返回 `[错误: …]` 后关闭。

## 远程桌面

在「远程管理 → 主机连接」中点击「添加主机」，选择 RDP 协议。创建、更新及查询沿用主机接口。可选字段 `protocol` 为 `ssh`、`rdp` 或 `vnc`，省略时按 SSH 处理。已保存主机不可切换协议。RDP 地址缺省端口为 3389，返回地址包含端口。桌面会话的单条 WebSocket 输入消息上限为 64 KiB。RDP 可绑定同类型凭据，也可在主机配置中保存域（可选）、用户名和密码。密码加密存储且不在 API 中返回，连接时由服务端读取。原先未绑定凭据的 RDP 主机需要编辑并补充登录信息。

```bash
isrvd_post "/remote/host" '{"name":"Desktop","protocol":"rdp","addr":"desktop.example.com","domain":"<DOMAIN>","user":"<USER>","password":"<PASS>"}'
```

浏览器通过 `GET /api/remote/rdp/:id` 建立 WebSocket，需独立连接权限。请使用 HTTPS。RDP 连接使用 TLS 1.2，支持 NLA 和仅 TLS 的主机。每次连接先检查证书链和主机名。证书无法通过系统验证且尚未信任，或与已记住的指纹不同时，连接会暂停并显示证书的 DER SHA-256 指纹。请通过可信渠道核对，随后选择「仅信任本次」或「记住此证书」。实际登录仍须匹配刚核对的指纹，校验通过后才会发送登录凭据。

记住的证书按 iSrvd 账号、已登记的主机及其地址保存在业务数据文件 `remote-rdp-trust.yml`。旧版主机中的已保存指纹会迁移为该主机的初始信任记录。节点视角使用交互文件通道，证书在实际发起 RDP 连接的节点上校验和保存。

WebSocket 先接收分辨率。需要确认时，服务端发送文本 JSON，字段为 `type: "certificate"`、`address`、`fingerprint`，以及证书变化时的 `previousFingerprint`。客户端在 90 秒内回复 `type: "certificate"`、原样返回 `fingerprint`，并将 `trust` 设为 `"once"` 或 `"remember"`。取消直接关闭 WebSocket。证书记录保存失败时，服务端发送 `type: "certificate-save-failed"`，继续当前已验证的会话。画面仍通过二进制消息发送。

打开页面后自动以 720p（1280×720）连接。连接后可通过顶部工具栏的分辨率下拉切换 720p、900p（1600×900）或 1080p（1920×1080）并重新连接，该下拉同时提供全屏。连接期间不调整远端尺寸。会话支持画面和基本键鼠输入。连接所需的登录信息来自主机配置或绑定的凭据。

### VNC 远程桌面

在「远程管理 → 主机连接」中新建 VNC 主机。地址默认使用 TCP 5900。填写 VNC 密码或绑定已有 VNC 凭据，密码必须为 1–8 字节。打开主机后自动连接，支持画面、键鼠和全屏。密码由服务端读取，不发送给浏览器。

```bash
isrvd_post "/remote/host" '{"name":"VNC desktop","protocol":"vnc","addr":"desktop.example.com","password":"<PASS>"}'
```

浏览器经 `GET /api/remote/vnc/:id` 升级到 WebSocket，需要该路由的访问权限。节点视角通过集群交互通道连接。支持 RFB 3.3、3.7 和 3.8 的标准 VNC 密码认证。浏览器访问 iSrvd 时使用 HTTPS；iSrvd 到 VNC 主机的标准 RFB 连接不加密，应置于可信网络或加密隧道内。
