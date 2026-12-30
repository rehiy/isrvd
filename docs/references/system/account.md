# 账户与成员管理 API

## 登录

登录页右上角可切换主题和语言，浏览器会记住选择。窄屏下工具条随页面滚动。启用系统的「减少动态效果」后，登录表单和完整的彩色标识会直接显示。

密码默认隐藏，可用输入框旁的按钮切换显示。提交登录时会重新隐藏密码。

在登录页空白处按空格可打开「iSrvd 跑酷」，游戏跟随登录页的语言和主题。游戏区域获得焦点时，按空格、↑ 或 W 跳跃，按 ↓ 或 S 下蹲或加速落地，按 Esc 关闭。点击游戏区域也可以跳跃。游戏结束后按空格、回车或点击「再玩一次」即可重玩。最高分只保存在当前浏览器。游戏打开期间焦点留在弹窗内，在登录表单中输入空格不会触发游戏。

```bash
isrvd_post "/account/login" '{"username":"<USER>","password":"<PASS>"}'
```

返回：`{"token": "eyJ...", "username": "<USER>"}`

已启用 TOTP 二次验证的账号首次密码校验通过时返回：

```json
{"username":"<USER>","twoFactorRequired":true}
```

控制台会自动聚焦验证码输入框。用户名和密码已填写时，输入或粘贴完整的 6 位数字验证码会自动提交一次登录请求。修改用户名或密码会清空验证码并返回密码验证步骤。使用脚本时，携带认证器验证码再次登录：

```bash
isrvd_post "/account/login" '{"username":"<USER>","password":"<PASS>","totpCode":"123456"}'
```

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| username | string | 是 | 用户名 |
| password | string | 是 | 密码 |
| totpCode | string | | TOTP 二次验证码；仅账号启用 TOTP 且密码登录时需要 |

缺少必填字段返回 400；用户名/密码错误、TOTP 无效、`password.disabled=true`（"密码登录已禁用"）返回 401。

> 通常使用 `isrvd_login` 命令而非直接调用此接口。启用 TOTP 后可使用 `isrvd_login <base_url> <username> <password> <totpCode>`，或使用已创建的 API Token。

## OIDC 登录

> 浏览器打开 `/api/account/oidc/login`，完成 OIDC Authorization Code Flow（302 页面跳转，不通过 API harness 调用）。

正常返回 302；OIDC 未启用或配置不全返回 400。回调成功和失败都重定向到应用首页，分别附带 `oidc_code` 或固定的 `oidc_error=login_failed`。失败详情不写入重定向地址，界面按当前语言展示提示。子路径部署时，`oidc.redirectUrl` 应使用带完整部署前缀的公开回调地址，例如 `https://console.example.com/ops/isrvd/api/account/oidc/callback` 会回跳到 `/ops/isrvd/`。无法从配置推导部署前缀时回跳到 `/`。

回调中的 `state` 校验通过后立即作废。后续兑换或校验失败时，从登录页重新发起登录，无需刷新原回调地址。

前端在发起登录的同一浏览器中向 `POST /api/account/oidc/exchange` 提交 `{"code":"<OIDC_CODE>"}`，并携带浏览器绑定 Cookie，以换取系统 JWT。登录码有效期 2 分钟、只能使用一次，每成员最多 10 个；仅复制登录码无法兑换。

返回：`{"token": "eyJ...", "username": "<USER>"}`

> OIDC 用户名取自 `oidc.usernameClaim`（默认 `sub`；id_token 中缺失时回落到 UserInfo 端点），必须存在于 `members.username`；不存在时登录失败，不会自动创建成员。`oidc_code` 是短期凭证，勿写入外部日志；代理 Header 登录模式下不显示 OIDC 登录入口。

## 列出路由权限

```bash
isrvd_get "/account/routes"
```

登录即可访问（`AccessAuth`）。返回按 `module`、`key` 排序的路由列表。

| 字段 | 类型 | 说明 |
|------|------|------|
| key | string | 路由权限键，格式为 `METHOD /api/path` |
| module | string | 模块名 |
| label | string | 路由显示名 |
| access | number | 访问级别：`0`=需要具体权限，`1`=登录即可访问，`-1`=匿名访问 |
| explicitGrant | boolean，可选 | 为 true 时，成员编辑界面的「全选」「只读」和模块勾选均不自动授予该项权限 |

> 路由未显式配置 `access` 时默认为 `0`，即需要具体权限。

## 创建 API Token

```bash
isrvd_post "/account/token" '{"name":"<TOKEN_NAME>","expiresIn":2592000}'
```

| 字段 | 类型 | 说明 |
|------|------|------|
| name | string | 可选，令牌名称 |
| expiresIn | number | 过期时间（秒）；不传或 ≤0 表示永不过期 |

返回：`{"token": "长效token...", "name": "<TOKEN_NAME>"}`。需要 `POST /api/account/token` 路由权限。

## 修改密码

```bash
isrvd_put "/account/password" '{"oldPassword":"<OLD>","newPassword":"<NEW>"}'
```

登录即可访问（`AccessAuth`）。`oldPassword` 必填（空返回 400"请输入原密码"），`newPassword` 必填且长度 ≥ `password.minLength`。改密后所有已签发的 JWT 和 API Token 失效。

## TOTP 二次验证

TOTP 仅作用于账号密码登录；Passkey、OIDC 登录和已签发的 API Token 不触发二次验证。

> 以下 4 个接口均为 `AccessPerm`（需具体路由权限），可按成员授权/撤销：`GET /api/account/2fa/status`、`POST /api/account/2fa/totp/begin`、`POST /api/account/2fa/totp/enable`、`POST /api/account/2fa/totp/disable`。非 founder 成员需在 `permissions` 中显式包含对应 key 才能管理自己的二次验证；founder 始终有权。

```bash
# 查询状态
isrvd_get "/account/2fa/status"
# 返回：{"enabled":true}

# 开始绑定，返回 secret 和 otpauth URI
isrvd_post "/account/2fa/totp/begin" '{}'
# 返回：{"secret":"BASE32...","uri":"otpauth://totp/..."}

# 在认证器 App 中添加后，提交验证码完成启用
isrvd_post "/account/2fa/totp/enable" '{"secret":"BASE32...","code":"123456"}'

# 禁用前需输入当前验证码
isrvd_post "/account/2fa/totp/disable" '{"code":"123456"}'
```

| 接口 | 请求字段 | 响应字段 | 说明 |
|------|----------|----------|------|
| `/account/2fa/status` | - | `enabled` boolean | 当前用户是否启用 TOTP |
| `/account/2fa/totp/begin` | - | `secret` string, `uri` string | 生成绑定密钥；`secret` 仅绑定流程返回 |
| `/account/2fa/totp/enable` | `secret` string, `code` string | - | 验证通过后保存密钥并启用 |
| `/account/2fa/totp/disable` | `code` string | - | 验证当前验证码后禁用 |

## 列出成员

```bash
isrvd_get "/account/members"
```

| 字段 | 类型 | 说明 |
|------|------|------|
| username | string | 用户名 |
| homeDirectory | string | 主目录（绝对路径） |
| founder | boolean | 是否为创始人 |
| description | string | 描述 |
| permissions | string[] | 权限列表 |
| twoFactor | object | `{"totp":{"enabled":bool}}`；密钥不返回 |

## 创建成员

```bash
isrvd_post "/account/member" '{"username":"<USER>","password":"<PASS>","homeDirectory":"<HOME_DIR>","description":"<DESC>","permissions":["GET /api/docker/containers","GET /api/docker/images"]}'
```

`username`、`password` 必填；`username` 为空或已存在返回 400；`password` 须 ≥ `password.minLength`（不足时返回 500）。`homeDirectory` 缺省为 `<rootDirectory>/<username>`，相对路径基于 `rootDirectory`，目录自动创建（0755），路径存在但不是目录返回 500。

## 更新成员

```bash
isrvd_put "/account/member/<USER>" '{"homeDirectory":"<HOME_DIR>","description":"<DESC>","permissions":["GET /api/docker/containers","GET /api/docker/images","GET /api/swarm/services"]}'
```

> 更新会**整体覆盖** `homeDirectory`、`description`、`permissions`：不传 `homeDirectory` 会重置为 `<rootDirectory>/<username>` 并自动创建目录；不传 `permissions` 会清空权限。请先 `GET /account/members` 取得当前值再修改提交。`password` 为空则不修改。创始人不能被修改或删除（返回 500）；成员不存在返回 404。

## 删除成员

```bash
isrvd_delete "/account/member/<USER>"
```

## Passkey 登录（无需认证）

```bash
# 开始登录（username 为空则使用可发现凭证）
isrvd_post "/account/passkey/login/begin" '{"username":"<USER>"}'
# 返回：{"sessionId":"...","options":{...}}

# 完成登录（凭证数据由浏览器 WebAuthn API 生成，直接发送 JSON）
isrvd_post "/account/passkey/login/finish?sessionId=<SESSION_ID>" '<CREDENTIAL_JSON>'
# 返回：{"token":"eyJ...","username":"<USER>"}
```

Passkey 未启用返回 400；`username` 不存在返回 400"用户验证失败"；`sessionId` 5 分钟有效且一次性，全局最多 100 个、每用户最多 5 个。

## Passkey 管理（需权限）

> 以下管理接口均为 `AccessPerm`（需具体路由权限），可按成员授权/撤销：`POST /api/account/passkey/register/begin`、`POST /api/account/passkey/register/finish`、`GET /api/account/passkey/credentials`、`PUT /api/account/passkey/credential/:id`、`DELETE /api/account/passkey/credential/:id`。非 founder 成员需在 `permissions` 中显式包含对应 key；founder 始终有权。Passkey **登录**（`/account/passkey/login/*`）仍为匿名访问，不受此限制。

```bash
# 开始注册
isrvd_post "/account/passkey/register/begin" '{"displayName":"<NAME>"}'
# 返回：{"sessionId":"...","options":{...}}

# 完成注册（凭证数据由浏览器 WebAuthn API 生成，直接发送 JSON）
isrvd_post "/account/passkey/register/finish?sessionId=<SESSION_ID>" '<CREDENTIAL_JSON>'

# 列出当前用户的凭证
isrvd_get "/account/passkey/credentials"
# 返回：[{"idBase64":"...","publicKeyBase64":"...","aaguidBase64":"...","signCount":0,"backupEligible":false,"backupState":false,"displayName":"...","addedAt":"..."}]
# signCount、backupState 在登录成功后更新到配置

# 重命名凭证（displayName 必填；凭证不存在返回 404）
isrvd_put "/account/passkey/credential/<CREDENTIAL_ID>" '{"displayName":"<NEW_NAME>"}'

# 删除凭证
isrvd_delete "/account/passkey/credential/<CREDENTIAL_ID>"
```
