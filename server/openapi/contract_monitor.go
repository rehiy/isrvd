package openapi

import (
	"net/http"
	"strconv"
)

// completeMonitorContract adds semantics unavailable from static Go type inference.
// It only changes monitoring operations and their dedicated schemas.
func (g *generator) completeMonitorContract(oa *OpenAPI) {
	if schema, ok := oa.Components.Schemas["monitor.CollectionStatus"].(map[string]any); ok {
		schema["required"] = []string{"state", "storageState", "lastAttemptAt", "lastSuccessAt", "lastSavedAt", "stale"}
		properties := schema["properties"].(map[string]any)
		properties["state"].(map[string]any)["enum"] = []string{"disabled", "unavailable", "waiting", "ready", "partial", "no_data", "failed"}
		properties["storageState"].(map[string]any)["enum"] = []string{"waiting", "ready", "failed"}
	}

	for path, name := range map[string]string{"/monitor/apisix": "Apisix", "/monitor/caddy": "Caddy"} {
		op := oa.Paths[path]["get"]
		if op == nil {
			continue
		}
		operation := op.(map[string]any)
		operation["description"] = "读取后台最新缓存或最近历史，不抓取上游、不修改网关配置。采样失败仍返回 200 并保留最近成功样本；state 表示采样状态，storageState 独立表示历史读写状态。历史保留最近 3 个自然日，Unix 对齐分桶每桶取最后一点（最多约 301 点），不是窗口平均或全窗口 P95。管理 API 不可用不影响此接口。"
		if name == "Caddy" {
			operation["description"] = operation["description"].(string) + " Caddy 仅统计 reverse_proxy handler，不代表全站唯一请求量；在途请求不等于 TCP 连接。"
		} else {
			operation["description"] = operation["description"].(string) + " APISIX HTTP 指标仅覆盖启用 Prometheus 插件的流量；活动连接来自 Nginx active，上游健康数为健康检查记录数量。"
		}
		parameters, _ := operation["parameters"].([]map[string]any)
		for _, parameter := range parameters {
			if parameter["name"] != "since" || parameter["in"] != "query" {
				continue
			}
			parameter["required"] = false
			parameter["description"] = "非负整数秒数，默认 0 只读取最新缓存（records=[]）；正数读取最近该窗口历史，超出保留期时裁剪。负数、非整数、溢出返回 400。"
			parameter["schema"] = map[string]any{"type": "integer", "format": "int64", "minimum": 0, "default": 0}
		}
		responses := operation["responses"].(map[string]any)
		for status, description := range map[int]string{
			http.StatusBadRequest: "时间窗口无效", http.StatusUnauthorized: "未认证",
			http.StatusForbidden:           "没有本监控来源的独立读取权限",
			http.StatusInternalServerError: "本次历史读取失败",
			http.StatusServiceUnavailable:  "监控服务不可用",
		} {
			responses[strconv.Itoa(status)] = map[string]any{
				"description": description,
				"content":     map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/APIResponse"}}},
			}
		}

		schema, ok := oa.Components.Schemas["monitor."+name+"MonitorResult"].(map[string]any)
		if !ok {
			continue
		}
		schema["required"] = []string{"configured", "interval", "state", "storageState", "lastAttemptAt", "stale", "records", "from", "to", "bucketSeconds"}
		properties := schema["properties"].(map[string]any)
		for key, description := range map[string]string{
			"configured":    "本代配置是否包含指标端点",
			"interval":      "采集间隔秒数：0 禁用后台采集，但历史仍可查询",
			"state":         "采样状态；上游离线不会作为整个查询的接口错误",
			"storageState":  "独立历史 IO 状态：waiting 尚未完成恢复/IO，ready 最近读写正常，failed 最近读或写失败；不表示逐样本 fsync 已完成",
			"lastAttemptAt": "最近采样尝试结束的 Unix 秒，尚未尝试为 0",
			"stale":         "未采到、禁用或样本年龄超过 max(3×interval,60) 秒；与采集失败状态分别判断",
			"latest":        "最新成功采样，尚无成功采样时省略；成功时间使用 latest.ts",
			"records":       "按时间升序的历史采样，无数据/最新查询时 []",
			"from":          "实际查询窗口起点 Unix 秒，最新缓存查询为 0",
			"to":            "查询服务器当前 Unix 秒",
			"bucketSeconds": "Unix 对齐历史桶宽（秒），最新缓存查询为 0",
		} {
			if property, ok := properties[key].(map[string]any); ok {
				property["description"] = description
			}
		}
		properties["state"].(map[string]any)["enum"] = []string{"unconfigured", "disabled", "waiting", "warming", "ready", "partial", "no_metrics", "fetch_failed", "parse_failed"}
		properties["storageState"].(map[string]any)["enum"] = []string{"waiting", "ready", "failed"}
		properties["interval"].(map[string]any)["enum"] = []int{0, 5, 15, 30, 60}

		if record, ok := oa.Components.Schemas[map[string]string{"Apisix": "apisix", "Caddy": "caddy"}[name]+".MonitorRecord"].(map[string]any); ok {
			record["required"] = []string{"ts", "epoch", "data"}
			recordProperties := record["properties"].(map[string]any)
			recordProperties["ts"].(map[string]any)["description"] = "成功采样的 Unix 秒"
			recordProperties["epoch"].(map[string]any)["description"] = "连续性标识；采集器重启、计数重置、标签变化或采集失败/断档后改变，不跨标识连接曲线"
		}
		if values, ok := oa.Components.Schemas[map[string]string{"Apisix": "apisix.MonitorValues", "Caddy": "caddy.MonitorValues"}[name]].(map[string]any); ok {
			values["description"] = "所有数值可缺省：缺省表示未知，不是 0。请求为 0 时延迟和 5xx 比例省略；缺少差分基线时速率省略。P95 为区间直方图估算，不是整个查询窗口 P95。"
			valueProperties := values["properties"].(map[string]any)
			for key, description := range map[string]string{
				"requestsPerSecond":     "请求累计计数的区间差分，req/s",
				"ingressBytesPerSecond": "请求字节区间速率，B/s", "egressBytesPerSecond": "响应字节区间速率，B/s",
				"http5xxPercent": "有状态码的响应中 HTTP 5xx 比例，%；不是 handler 错误率",
				"latencyMs":      "区间平均请求耗时，ms", "p95LatencyMs": "区间 P95 耗时估算，ms；分桶不兼容或落入无限桶时省略",
				"activeConnections": "APISIX Nginx active 连接数", "inFlightRequests": "Caddy 处理中的代理请求数，不是 TCP 连接",
				"etcdReachable":    "APISIX etcd 可达性，0/1",
				"healthyUpstreams": "APISIX 健康检查正常记录数", "unhealthyUpstreams": "APISIX 健康检查异常记录数",
			} {
				if property, ok := valueProperties[key].(map[string]any); ok {
					property["description"] = description
				}
			}
		}
	}
}

// completeResourceMonitorContract 补齐主机、单容器和批量样本的独立查询契约。
func completeResourceMonitorContract(oa *OpenAPI, schemas map[string]*SchemaInfo) {
	for _, source := range []string{"host", "container", "containers"} {
		raw := oa.Paths["/monitor/"+source]["get"]
		if raw == nil {
			continue
		}
		op := raw.(map[string]any)
		parameters := []map[string]any{}
		payload := buildDataSchema("monitor.ContainerSnapshotResult", schemas)
		if source == "containers" {
			op["description"] = "批量读取同一引擎的有效后台容器样本，不请求 Docker、不触发采集。采集禁用时返回 enabled=false 和空数组。另需 GET /api/docker/containers 权限。"
		} else {
			op["description"] = "查询最近历史，默认窗口 3600 秒；since=0 即时采集，不写入历史。非法、负数或溢出的窗口回退为 3600 秒。采集禁用不影响已有历史或即时采集。历史保留最近 3 个自然日，按有效窗口降采样。"
			parameters = append(parameters, map[string]any{
				"name": "since", "in": "query", "required": false,
				"description": "历史窗口秒数，默认 3600；0 返回即时单条记录或 null，正数返回记录数组。非法值回退为 3600。",
				"schema":      map[string]any{"type": "integer", "format": "int64", "minimum": 0, "default": 3600},
			})
			record := buildDataSchema("monitor.Record", schemas)
			if source == "host" {
				record = map[string]any{"type": "object", "required": []string{"ts", "data"}, "properties": map[string]any{
					"ts": map[string]any{"type": "integer", "format": "int64"}, "data": buildDataSchema("local.HostStat", schemas),
				}}
			} else {
				op["description"] = op["description"].(string) + " 容器 ID 必填；传 name 时先核对当前实例名称，再读取同名容器重建前后的历史。Docker 不可用不妨碍按 ID 读取已保存历史，即时采集失败返回 null。"
				parameters = append(parameters,
					map[string]any{"name": "id", "in": "query", "required": true, "description": "完整或唯一短容器 ID", "schema": map[string]any{"type": "string"}},
					map[string]any{"name": "name", "in": "query", "required": false, "description": "仅历史查询可选，关联同名容器重建前后的记录", "schema": map[string]any{"type": "string"}},
				)
			}
			payload = map[string]any{"anyOf": []any{
				record, map[string]any{"type": "array", "items": record},
				map[string]any{"type": "object", "nullable": true, "enum": []any{nil}},
			}}
		}
		op["parameters"] = parameters
		responses := op["responses"].(map[string]any)
		for status, description := range map[int]string{
			http.StatusBadRequest: "缺少容器 ID", http.StatusUnauthorized: "未认证",
			http.StatusForbidden:           "缺少本监控来源读取权限或批量读取所需的容器列表权限",
			http.StatusInternalServerError: "历史读取失败", http.StatusServiceUnavailable: "监控采集器未启动",
		} {
			if status == http.StatusBadRequest && source != "container" {
				continue
			}
			responses[strconv.Itoa(status)] = map[string]any{
				"description": description,
				"content":     map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/APIResponse"}}},
			}
		}
		response := responses["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
		response["schema"] = map[string]any{"allOf": []any{
			map[string]any{"$ref": "#/components/schemas/APIResponse"},
			map[string]any{"type": "object", "properties": map[string]any{"payload": payload}},
		}}
	}
	for name, fields := range map[string][]string{
		"monitor.ContainerSnapshotResult": {"enabled", "ts", "maxAgeSeconds", "samples"},
		"docker.ContainerSnapshotSample":  {"id", "ts"},
	} {
		if schema, ok := oa.Components.Schemas[name].(map[string]any); ok {
			schema["required"] = fields
		}
	}
}
