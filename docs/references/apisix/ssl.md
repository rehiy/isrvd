# APISIX SSL、PluginConfig、插件 API

## SSL 证书

| 字段 | 类型 | 说明 |
|------|------|------|
| id | string | 证书 ID |
| snis | string[] | 域名列表 |
| cert | string | 证书（PEM） |
| key | string | 私钥（PEM，仅写入；读取和写入响应均不会返回） |
| status | number | 可选；`1`=启用, `0`=禁用，不传时由 APISIX 默认为 `1` |
| create_time | number | 创建时间（只读，Unix 秒） |
| update_time | number | 更新时间（只读，Unix 秒） |

```bash
isrvd_get "/apisix/ssls"
isrvd_get "/apisix/ssl/<SSL_ID>"
isrvd_post "/apisix/ssl" '{"cert":"<CERT_PEM>","key":"<KEY_PEM>","snis":["<DOMAIN>"]}'
isrvd_put "/apisix/ssl/<SSL_ID>" '{"cert":"<CERT_PEM>","key":"<KEY_PEM>","snis":["<DOMAIN>"]}'
isrvd_delete "/apisix/ssl/<SSL_ID>"
```

- 创建：`snis`、`cert`、`key` 均必填
- 更新：实际调用 APISIX `PATCH /ssls/<ID>`（部分合并）；`snis` 必填，`cert` / `key` 留空则保留原值

---

## PluginConfig

| 字段 | 类型 | 说明 |
|------|------|------|
| id | string | 配置 ID |
| desc | string | 描述 |
| plugins | object | 插件配置集合 |
| create_time | number | 创建时间（只读，Unix 秒） |
| update_time | number | 更新时间（只读，Unix 秒） |

```bash
isrvd_get "/apisix/plugin-configs"
isrvd_get "/apisix/plugin-config/<CONFIG_ID>"
isrvd_post "/apisix/plugin-config" '{"desc":"<DESC>","plugins":{...}}'
isrvd_put "/apisix/plugin-config/<CONFIG_ID>" '{"desc":"<DESC>","plugins":{...}}'
isrvd_delete "/apisix/plugin-config/<CONFIG_ID>"
```

`plugins` 必填且非空（否则 500）。创建时 `id` 由服务端生成 UUID v7，请求体中的 `id` 被忽略。创建和更新均为 `PUT /plugin_configs/<ID>` 全量替换（`desc` 不传即清空，未包含的插件被移除）。

---

## 插件列表

```bash
isrvd_get "/apisix/plugins"
```

返回 APISIX 已加载的插件名称及配置 schema。
