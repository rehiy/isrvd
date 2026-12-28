# Caddy SSL 证书 API

> Caddy 证书有 4 种来源：`file`（`apps.tls.certificates.load_files`）、`pem`（`apps.tls.certificates.load_pem`）、`automate`（`apps.tls.automation.policies[].subjects`）、`cached`（Caddy 运行时已签发证书缓存）。
> 后端用复合主键 `<source>-<index>` 统一定位可管理证书（例如 `file-0`、`pem-1`、`automate-2`）；`cached` 为只读运行时证书，不支持编辑/删除。

## 列出证书

```bash
isrvd_get "/caddy/certs"
```

`payload` 为证书数组。自动签出的证书从 Caddy 显式配置的 `storage.root` 下的 `certificates/` 读取（一体化镜像默认根目录为 `/data/caddy`）。缓存读取不完整时，`message` 会给出提示，`payload` 仍包含可读的证书。

| 字段 | 类型 | 说明 |
|------|------|------|
| key | string | 只读标识；可管理证书为 `<source>-<index>`，`cached` 为 `cached-<相对 storage root 的 .crt 路径>` |
| source | string | `file` / `pem` / `automate` / `cached` |
| subject | string | 证书域名：`automate` / `cached` 为目标域名；`file` / `pem` 取证书 CN，CN 为空取首个 SAN |
| certificate | string | `file`: 路径；`pem`: PEM 文本；`automate` / `cached`: 不返回 |
| tags | string[] | Caddy 内部标签（可选） |
| format | string | 仅 `file` 使用，证书格式（默认 PEM） |
| issuer | string | 签发机构 Common Name（从证书内容解析，`automate` 通常为空） |
| notBefore | string | 证书生效时间（RFC3339，`automate` 通常为空） |
| notAfter | string | 证书过期时间（RFC3339，`automate` 通常为空） |
| sans | string[] | Subject Alternative Names（DNS） |

> 列表接口不返回 `keyContent`；更新时留空（含纯空白）表示保留原私钥。`keyContent` 非空时（新建与更新）均会去除首尾空白后保存。

## 添加证书

```bash
# 来源 1: 磁盘文件
isrvd_post "/caddy/cert" '{
  "source": "file",
  "certificate": "/etc/caddy/example.crt",
  "keyContent": "/etc/caddy/example.key",
  "tags": ["example", "prod"]
}'

# 来源 2: 内联 PEM（适合不愿写盘的小规模部署）
isrvd_post "/caddy/cert" '{
  "source": "pem",
  "certificate": "-----BEGIN CERTIFICATE-----\nMIIDxxx...\n-----END CERTIFICATE-----",
  "keyContent": "-----BEGIN PRIVATE KEY-----\nMIIEvxxx...\n-----END PRIVATE KEY-----"
}'

# 来源 3: 自动签发（ACME）
isrvd_post "/caddy/cert" '{
  "source": "automate",
  "subject": "example.com"
}'
```

| source | 必填字段 |
|---|---|
| `file` | `certificate`（证书路径）、`keyContent`（私钥路径） |
| `pem` | `certificate`（证书 PEM）、`keyContent`（私钥 PEM） |
| `automate` | `subject`（主机名） |

`source` 必填，其他值返回"不支持的证书来源"。

> ⚠️ 内联 PEM 作为字符串写入 Caddy 完整配置，`GET /caddy/config` 会返回私钥原文；敏感场景优先用 `file` 来源 + 文件系统权限控制。
>
> ⚠️ `automate` 的 subject 追加到第一条 automation policy；若首条是 `PUT /caddy/global` 创建的全局默认策略，它会变成只作用于该域名，全局 ACME / on_demand 设置随之失效。

## 更新证书

```bash
# key 是列表返回里的 key 字段
isrvd_put "/caddy/cert/file-0" '{
  "source": "file",
  "certificate": "/etc/caddy/new.crt",
  "keyContent": "/etc/caddy/new.key"
}'
```

> 不允许跨来源更新（例如 `file-0 → pem`），换来源请先删除再创建；`source` 可省略（以 `key` 为准），与 `key` 不一致返回 400。
> 更新为全量替换：`file` / `pem` 需提交 `certificate`，`automate` 需提交 `subject`；`tags`、`format` 按请求覆盖（不传即清空）；仅 `keyContent` 留空（含纯空白）时保留原私钥。证书不存在返回 400。`automate-<n>` 的序号为所有 policy 的 subjects 依次编号。

## 删除证书

```bash
isrvd_delete "/caddy/cert/automate-0"
```

> 删除会触发整体配置 reload，相同 source 下后续元素的 index 会前移。

## 典型工作流

### 把通配符证书铺到所有 Caddy 路由

```bash
# 1. 把证书写到 filer 内（容器可读路径）
isrvd_upload "/filer/upload" "file" "wildcard.example.com.crt" "path=caddy/certs"
isrvd_upload "/filer/upload" "file" "wildcard.example.com.key" "path=caddy/certs"

# 2. 在 Caddy 中引用
isrvd_post "/caddy/cert" '{
  "source": "file",
  "certificate": "/data/caddy/certs/wildcard.example.com.crt",
  "keyContent": "/data/caddy/certs/wildcard.example.com.key"
}'

# 3. 创建路由（同域名会自动匹配证书）
isrvd_post "/caddy/route" '{
  "match": [{"host": ["api.example.com"]}],
  "handle": [{"handler": "reverse_proxy", "upstreams": [{"dial": "backend:8080"}]}]
}'
```

### 启用自动签发

```bash
# 前置条件：caddy 容器需要能从外网访问 80/443，或配置 DNS-01 challenge
isrvd_post "/caddy/cert" '{"source": "automate", "subject": "example.com"}'
isrvd_post "/caddy/cert" '{"source": "automate", "subject": "api.example.com"}'
```
