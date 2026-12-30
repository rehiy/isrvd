# APISIX 路由 API

## 列出路由

```bash
isrvd_get "/apisix/routes"
```

| 字段 | 类型 | 说明 |
|------|------|------|
| id | string | 路由 ID |
| name | string | 名称 |
| uri | string | 匹配路径 |
| uris | string[] | 匹配路径（多个） |
| host | string | 匹配域名 |
| hosts | string[] | 匹配域名（多个） |
| desc | string | 描述 |
| status | number | `1`=启用, `0`=禁用 |
| priority | number | 优先级（越大越优先） |
| enable_websocket | boolean | WebSocket 代理 |
| plugin_config_id | string | 插件配置 ID |
| service_id | string | 所属 Service ID（只读，编辑时原样保留） |
| upstream_id | string | 上游 ID |
| upstream | object | 内联上游 |
| plugins | object | 插件配置 |
| consumers | string[] | 授权消费者（只读）；仅 `GET /apisix/whitelist` 响应会填充，路由列表/详情通常不返回 |
| timeout | object | 路由级覆盖，优先于上游超时；设置时 `connect`、`send`、`read` 均须为正整数（秒） |
| create_time | number | 创建时间（只读，Unix 秒） |
| update_time | number | 更新时间（只读，Unix 秒） |

请求体中的 `id`、`consumers`、`create_time`、`update_time` 会被忽略。

在控制台新建或修改内联上游节点时，主机和端口须同时填写。端口只接受 1 到 65535 之间的十进制整数。选中转发规则后手动修改端口也会校验，填写有误时无法提交。

内联 `upstream` 的 Host 配置（引用 `upstream_id` 时由该上游统一管理）：

| 字段 | 类型 | 说明 |
|------|------|------|
| pass_host | string | `pass`（默认，透传客户端 Host）、`node`（使用节点 Host）、`rewrite`（指定 Host） |
| upstream_host | string | `pass_host=rewrite` 时填写 |

```bash
isrvd_post "/apisix/route" '{"name":"<NAME>","uri":"/*","status":1,"upstream":{"type":"roundrobin","scheme":"https","nodes":{"<HOST>:443":1},"pass_host":"rewrite","upstream_host":"backend.example.com"}}'
```

## 查看路由详情

```bash
isrvd_get "/apisix/route/<ROUTE_ID>"
```

## 创建路由

- 必填：`name`，以及 `uri` / `uris` 之一
- `status` 不传按 `0`（禁用）提交，需要启用时显式传 `1`；`priority` 不传为 `0`；`enable_websocket=false` 不下发
- 同时传入时 `uris` 优先于 `uri`、`hosts` 优先于 `host`、`upstream_id` 优先于 `upstream`
- 请求体绑定失败返回 400，其余业务错误返回 500；APISIX 不可用时 `/apisix/*` 返回 503

```bash
# 最小
isrvd_post "/apisix/route" '{"name":"<NAME>","uri":"<URI>","status":1,"upstream":{"type":"roundrobin","nodes":{"<HOST>:<PORT>":1}}}'

# 完整（所有值通过 API 查询获取，不要假设）
isrvd_post "/apisix/route" '{
  "name": "<NAME>",
  "uri": "<URI>",
  "host": "<DOMAIN>",
  "status": 1,
  "priority": 10,
  "enable_websocket": true,
  "upstream": {"type":"roundrobin","nodes":{"<HOST>:<PORT>":1}},
  "plugins": {
    "proxy-rewrite": {"regex_uri": ["^/api/v1/(.*)", "/$1"]},
    "limit-req": {"rate":100,"burst":50,"key_type":"var","key":"remote_addr","rejected_code":429}
  }
}'
```

## 更新路由

```bash
isrvd_put "/apisix/route/<ROUTE_ID>" '{"name":"<NAME>","uri":"<URI>","status":1,"upstream":{"type":"roundrobin","nodes":{"<HOST>:<PORT>":1}}}'
```

更新先读取路由，再调用 APISIX `PUT /routes/<ID>`。上表字段为全量替换：未传字段会被移除（含 `plugins`、`status`）；上表之外的 APISIX 路由字段（`methods`、`remote_addrs`、`vars`、`labels` 等）原样保留，不会因编辑路由而丢失访问限制。路由不存在时返回 500。仅校验 `name` 必填，不校验 `uri`/`uris`。

## 启用/禁用路由

```bash
isrvd_patch "/apisix/route/<ROUTE_ID>/status" '{"status":0}'  # 禁用
isrvd_patch "/apisix/route/<ROUTE_ID>/status" '{"status":1}'  # 启用
```

`status` 缺省按 `0`（禁用）处理，取值须为 `0` 或 `1`，否则返回 500。

## 指标开关

**PUT** `/api/apisix/metrics`：开启或关闭 `prometheus` 插件（ID 为 `isrvd-metrics` 的 Global Rule），抓取出口为 `GET /api/metrics/apisix`。

```bash
isrvd_put "/apisix/metrics" '{"enabled":true}'
```

| 字段 | 类型 | 说明 |
|------|------|------|
| `enabled` | boolean | `true` 开启，`false` 关闭（必填，缺失或为 null 返回 400） |

立即生效，Admin API 调用失败返回 502；关闭时若其他全局规则仍启用该插件返回 409，不修改任何规则。状态查询与抓取说明见 [监控指标 API](../metrics.md)。

## 删除路由

```bash
isrvd_delete "/apisix/route/<ROUTE_ID>"
```
