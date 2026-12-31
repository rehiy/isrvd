package apisix

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/apisix"
	"isrvd/server/config"
)

func expectApisixError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

func TestApisixServiceValidationBranches(t *testing.T) {
	s, _ := newApisixAdminFake(t)
	ctx := t.Context()
	route := apisix.Route{Name: "new", URIs: []string{"/new"}}
	ssl := apisix.SSL{Snis: []string{"a.example"}, Cert: "cert-pem", Key: "key-pem"}
	upstream := apisix.Upstream{Name: "api", Type: "roundrobin", Nodes: map[string]int{"127.0.0.1:80": 1}}
	pluginConfig := apisix.PluginConfig{Plugins: map[string]any{"limit-count": map[string]any{}}}

	for _, tt := range []struct {
		name, want string
		call       func() error
	}{
		{"route inspect empty", "路由 ID 不能为空", func() error { _, err := s.RouteInspect(ctx, ""); return err }},
		{"route create no name", "路由名称不能为空", func() error { _, err := s.RouteCreate(ctx, apisix.Route{}); return err }},
		{"route create no uri", "URI 或 URIs 不能为空", func() error { _, err := s.RouteCreate(ctx, apisix.Route{Name: "new"}); return err }},
		{"route update no id", "路由 ID 不能为空", func() error { _, err := s.RouteUpdate(ctx, "", route); return err }},
		{"route update no name", "路由名称不能为空", func() error { _, err := s.RouteUpdate(ctx, "r1", apisix.Route{}); return err }},
		{"route status no id", "路由 ID 不能为空", func() error { return s.RouteStatusPatch(ctx, "", 1) }},
		{"route status invalid", "状态值必须为 1", func() error { return s.RouteStatusPatch(ctx, "r1", 2) }},
		{"route delete no id", "路由 ID 不能为空", func() error { return s.RouteDelete(ctx, "") }},
		{"ssl inspect empty", "SSL 证书 ID 不能为空", func() error { _, err := s.SSLInspect(ctx, ""); return err }},
		{"ssl create no sni", "SNI 不能为空", func() error { _, err := s.SSLCreate(ctx, apisix.SSL{}); return err }},
		{"ssl create no cert", "证书内容不能为空", func() error { _, err := s.SSLCreate(ctx, apisix.SSL{Snis: ssl.Snis}); return err }},
		{"ssl create no key", "私钥内容不能为空", func() error {
			_, err := s.SSLCreate(ctx, apisix.SSL{Snis: ssl.Snis, Cert: ssl.Cert})
			return err
		}},
		{"ssl update no id", "SSL 证书 ID 不能为空", func() error { _, err := s.SSLUpdate(ctx, "", ssl); return err }},
		{"ssl update no sni", "SNI 不能为空", func() error { _, err := s.SSLUpdate(ctx, "1", apisix.SSL{}); return err }},
		{"ssl delete no id", "SSL 证书 ID 不能为空", func() error { return s.SSLDelete(ctx, "") }},
		{"upstream inspect empty", "Upstream ID 不能为空", func() error { _, err := s.UpstreamInspect(ctx, ""); return err }},
		{"upstream create no name", "Upstream 名称不能为空", func() error { _, err := s.UpstreamCreate(ctx, apisix.Upstream{}); return err }},
		{"upstream create no type", "Upstream 类型不能为空", func() error {
			_, err := s.UpstreamCreate(ctx, apisix.Upstream{Name: "api"})
			return err
		}},
		{"upstream create no nodes", "Upstream 节点不能为空", func() error {
			_, err := s.UpstreamCreate(ctx, apisix.Upstream{Name: "api", Type: "roundrobin"})
			return err
		}},
		{"upstream update no id", "Upstream ID 不能为空", func() error { _, err := s.UpstreamUpdate(ctx, "", upstream); return err }},
		{"upstream update no name", "Upstream 名称不能为空", func() error {
			_, err := s.UpstreamUpdate(ctx, "1", apisix.Upstream{})
			return err
		}},
		{"upstream update no type", "Upstream 类型不能为空", func() error {
			_, err := s.UpstreamUpdate(ctx, "1", apisix.Upstream{Name: "api"})
			return err
		}},
		{"upstream update no nodes", "Upstream 节点不能为空", func() error {
			_, err := s.UpstreamUpdate(ctx, "1", apisix.Upstream{Name: "api", Type: "roundrobin"})
			return err
		}},
		{"upstream delete no id", "Upstream ID 不能为空", func() error { return s.UpstreamDelete(ctx, "") }},
		{"plugin config inspect empty", "Plugin Config ID 不能为空", func() error { _, err := s.PluginConfigInspect(ctx, ""); return err }},
		{"plugin config create empty", "插件配置不能为空", func() error {
			_, err := s.PluginConfigCreate(ctx, apisix.PluginConfig{})
			return err
		}},
		{"plugin config update no id", "Plugin Config ID 不能为空", func() error {
			_, err := s.PluginConfigUpdate(ctx, "", pluginConfig)
			return err
		}},
		{"plugin config update empty", "插件配置不能为空", func() error {
			_, err := s.PluginConfigUpdate(ctx, "1", apisix.PluginConfig{})
			return err
		}},
		{"plugin config delete no id", "Plugin Config ID 不能为空", func() error { return s.PluginConfigDelete(ctx, "") }},
		{"consumer create empty", "用户名不能为空", func() error { _, err := s.ConsumerCreate(ctx, "", "", nil); return err }},
		{"consumer update empty", "用户名不能为空", func() error { return s.ConsumerUpdate(ctx, "", "", nil) }},
		{"consumer delete empty", "用户名不能为空", func() error { return s.ConsumerDelete(ctx, "") }},
		{"consumer key inspect invalid", "参数无效", func() error { _, err := s.ConsumerKeyInspect(ctx, "bad name"); return err }},
		{"whitelist user no username", "用户名不能为空", func() error {
			_, err := s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1"})
			return err
		}},
		{"whitelist user no key", "key-auth key 不能为空", func() error {
			_, err := s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "bob"})
			return err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) { expectApisixError(t, tt.call(), tt.want) })
	}
}

func TestApisixServiceAdminFailureBranches(t *testing.T) {
	s, f := newApisixAdminFake(t)
	ctx := t.Context()
	route := apisix.Route{Name: "updated", URIs: []string{"/updated"}}
	ssl := apisix.SSL{Snis: []string{"a.example"}, Cert: "cert-pem", Key: "key-pem"}
	upstream := apisix.Upstream{Name: "api", Type: "roundrobin", Nodes: map[string]int{"127.0.0.1:80": 1}}
	pluginConfig := apisix.PluginConfig{Plugins: map[string]any{"limit-count": map[string]any{}}}
	const rulePath = "/global_rules/" + metricsRuleID

	for _, tt := range []struct {
		name, method, path, prefix, want string
		setup                            func()
		call                             func() error
	}{
		{"route list", http.MethodGet, "/routes", "", "获取路由列表失败", nil, func() error { _, err := s.RouteList(ctx); return err }},
		{"route inspect", http.MethodGet, "/routes/r1", "", "获取路由详情失败", nil, func() error { _, err := s.RouteInspect(ctx, "r1"); return err }},
		{"route create", http.MethodPost, "/routes", "", "创建路由失败", nil, func() error { _, err := s.RouteCreate(ctx, route); return err }},
		{"route update read", http.MethodGet, "/routes/r1", "", "更新路由失败", nil, func() error { _, err := s.RouteUpdate(ctx, "r1", route); return err }},
		{"route update write", http.MethodPut, "/routes/r1", "", "更新路由失败", nil, func() error { _, err := s.RouteUpdate(ctx, "r1", route); return err }},
		{"route status", http.MethodPatch, "/routes/r1", "", "更新路由状态失败", nil, func() error { return s.RouteStatusPatch(ctx, "r1", 0) }},
		{"route delete", http.MethodDelete, "/routes/r1", "", "删除路由失败", nil, func() error { return s.RouteDelete(ctx, "r1") }},
		{"ssl list", http.MethodGet, "/ssls", "", "获取证书列表失败", nil, func() error { _, err := s.SSLList(ctx); return err }},
		{"ssl inspect", http.MethodGet, "/ssls/1", "", "获取证书详情失败", nil, func() error { _, err := s.SSLInspect(ctx, "1"); return err }},
		{"ssl create", http.MethodPost, "/ssls", "", "创建证书失败", nil, func() error { _, err := s.SSLCreate(ctx, ssl); return err }},
		{"ssl update", http.MethodPatch, "/ssls/1", "", "更新证书失败", nil, func() error { _, err := s.SSLUpdate(ctx, "1", ssl); return err }},
		{"ssl delete", http.MethodDelete, "/ssls/1", "", "删除证书失败", nil, func() error { return s.SSLDelete(ctx, "1") }},
		{"upstream list", http.MethodGet, "/upstreams", "", "获取上游列表失败", nil, func() error { _, err := s.UpstreamList(ctx); return err }},
		{"upstream inspect", http.MethodGet, "/upstreams/1", "", "获取上游详情失败", nil, func() error { _, err := s.UpstreamInspect(ctx, "1"); return err }},
		{"upstream create", http.MethodPost, "/upstreams", "", "创建上游失败", nil, func() error { _, err := s.UpstreamCreate(ctx, upstream); return err }},
		{"upstream update", http.MethodPut, "/upstreams/1", "", "更新上游失败", nil, func() error { _, err := s.UpstreamUpdate(ctx, "1", upstream); return err }},
		{"upstream delete", http.MethodDelete, "/upstreams/1", "", "删除上游失败", nil, func() error { return s.UpstreamDelete(ctx, "1") }},
		{"plugin list", http.MethodGet, "/plugins", "", "获取插件列表失败", nil, func() error { _, err := s.PluginList(ctx); return err }},
		{"plugin config list", http.MethodGet, "/plugin_configs", "", "获取插件配置列表失败", nil, func() error { _, err := s.PluginConfigList(ctx); return err }},
		{"plugin config inspect", http.MethodGet, "/plugin_configs/1", "", "获取插件配置详情失败", nil, func() error { _, err := s.PluginConfigInspect(ctx, "1"); return err }},
		{"plugin config create", "", "", http.MethodPut + " /plugin_configs/", "创建插件配置失败", nil, func() error {
			_, err := s.PluginConfigCreate(ctx, pluginConfig)
			return err
		}},
		{"plugin config update", http.MethodPut, "/plugin_configs/1", "", "更新插件配置失败", nil, func() error {
			_, err := s.PluginConfigUpdate(ctx, "1", pluginConfig)
			return err
		}},
		{"plugin config delete", http.MethodDelete, "/plugin_configs/1", "", "删除插件配置失败", nil, func() error { return s.PluginConfigDelete(ctx, "1") }},
		{"consumer list", http.MethodGet, "/consumers", "", "获取消费者列表失败", nil, func() error { _, err := s.ConsumerList(ctx); return err }},
		{"consumer create", http.MethodPut, "/consumers/bob", "", "创建消费者失败", nil, func() error {
			_, err := s.ConsumerCreate(ctx, "bob", "", map[string]any{"key-auth": map[string]any{"key": "k"}})
			return err
		}},
		{"consumer update read", http.MethodGet, "/consumers/alice", "", "更新消费者失败", nil, func() error { return s.ConsumerUpdate(ctx, "alice", "", nil) }},
		{"consumer update write", http.MethodPut, "/consumers/alice", "", "更新消费者失败", nil, func() error { return s.ConsumerUpdate(ctx, "alice", "", nil) }},
		{"consumer delete", http.MethodDelete, "/consumers/bob", "", "删除消费者失败", nil, func() error { return s.ConsumerDelete(ctx, "bob") }},
		{"consumer key inspect", http.MethodGet, "/consumers/alice", "", "Apisix 返回错误状态码", nil, func() error {
			_, err := s.ConsumerKeyInspect(ctx, "alice")
			return err
		}},
		{"consumer key update", http.MethodPut, "/consumers/alice", "", "Apisix 返回错误状态码", nil, func() error {
			_, err := s.ConsumerKeyUpdate(ctx, "alice", ConsumerKeyUpdateRequest{Key: "k"})
			return err
		}},
		{"metrics status", http.MethodGet, "/global_rules", "", "获取全局规则列表失败", nil, func() error {
			_, err := s.MetricsStatus(ctx)
			return err
		}},
		{"metrics enable listing", http.MethodGet, "/global_rules", "", "获取全局规则列表失败", nil, func() error { return s.MetricsUpdate(ctx, true) }},
		{"metrics enable save", http.MethodPut, rulePath, "", "开启 APISIX 指标失败", nil, func() error { return s.MetricsUpdate(ctx, true) }},
		{"metrics disable delete", http.MethodDelete, rulePath, "", "关闭 APISIX 指标失败", func() {
			f.setGlobalRule(metricsRuleID, map[string]any{"prometheus": map[string]any{"prefer_name": true}})
		}, func() error { return s.MetricsUpdate(ctx, false) }},
		{"metrics disable save", http.MethodPut, rulePath, "", "关闭 APISIX 指标失败", func() {
			f.setGlobalRule(metricsRuleID, map[string]any{
				"prometheus":  map[string]any{"prefer_name": true},
				"limit-count": map[string]any{"count": 1},
			})
		}, func() error { return s.MetricsUpdate(ctx, false) }},
		{"whitelist list", http.MethodGet, "/routes", "", "获取访问授权失败", nil, func() error { _, err := s.WhitelistList(ctx); return err }},
		{"consumer delete acl read", http.MethodGet, "/routes", "", "获取访问授权失败", nil, func() error { return s.ConsumerDelete(ctx, "bob") }},
		{"whitelist inspect route", http.MethodGet, "/routes/r1", "", "获取路由详情失败", nil, func() error {
			_, err := s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: "r1", Consumers: []string{}})
			return err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setup != nil {
				tt.setup()
			}
			inject := func(on bool) {
				if tt.prefix != "" {
					f.failMatching(tt.prefix, on)
				} else {
					f.fail(tt.method, tt.path, on)
				}
			}
			inject(true)
			defer inject(false)
			defer f.clearGlobalRule(metricsRuleID)
			expectApisixError(t, tt.call(), tt.want)
		})
	}
}

func TestApisixAuthSourcesAndInheritedACL(t *testing.T) {
	s, f := newApisixAdminFake(t)
	ctx := t.Context()
	f.setRoute("pc-route", map[string]any{"id": "pc-route", "plugin_config_id": "pc1", "plugins": map[string]any{}})
	f.setRoute("svc-route", map[string]any{"id": "svc-route", "service_id": "svc1", "plugins": map[string]any{}})
	f.setPluginConfig("pc1", map[string]any{
		"consumer-restriction": map[string]any{"whitelist": []any{"shared"}},
		"jwt-auth":             map[string]any{},
	})
	f.setService("svc1", map[string]any{"key-auth": map[string]any{}})
	f.setPluginCatalogEntry("jwt-auth", map[string]any{"type": "auth"})

	_, info, err := s.inspectRouteAuth(ctx, "pc-route")
	if !errors.Is(err, apisix.ErrACLInherited) || info != nil {
		t.Fatalf("inherited ACL = %+v (%v)", info, err)
	}
	if _, err := s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: "pc-route", Consumers: []string{"alice"}}); !errors.Is(err, apisix.ErrACLInherited) {
		t.Fatalf("WhitelistCreate inherited = %v", err)
	}
	if _, err := s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "pc-route", Username: "alice", Key: "k"}); !errors.Is(err, apisix.ErrACLInherited) {
		t.Fatalf("WhitelistUserCreate inherited = %v", err)
	}

	// 同一 PluginConfig 不再提供 ACL，但认证由别处管理：不写入 key-auth，也不要求 Consumer 配置 key-auth。
	f.deletePluginConfigField("pc1", "consumer-restriction")
	f.setConsumer("alice", map[string]any{"username": "alice"})
	_, info, err = s.inspectRouteAuth(ctx, "pc-route")
	if err != nil || !info.ManagedElsewhere || info.ACLInherited {
		t.Fatalf("managed elsewhere = %+v (%v)", info, err)
	}
	if _, err := s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: "pc-route", Consumers: []string{"alice"}}); err != nil {
		t.Fatalf("managed elsewhere create = %v", err)
	}
	if _, ok := f.routePlugins("pc-route")["key-auth"]; ok {
		t.Fatal("key-auth was written on a route managed elsewhere")
	}

	// Service 引用同样提供认证来源。
	_, info, err = s.inspectRouteAuth(ctx, "svc-route")
	if err != nil || !info.ManagedElsewhere || info.ACLInherited {
		t.Fatalf("service auth = %+v (%v)", info, err)
	}
	if _, err := s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: "svc-route", Consumers: []string{}}); err != nil {
		t.Fatalf("service route delete ACL = %v", err)
	}

	for _, tt := range []struct {
		name, method, path, want string
		routeID                  string
	}{
		{"plugin config read", http.MethodGet, "/plugin_configs/pc1", "获取插件配置详情失败", "pc-route"},
		{"service read", http.MethodGet, "/services/svc1", "获取插件配置详情失败", "svc-route"},
		{"plugin catalog", http.MethodGet, "/plugins", "获取插件配置详情失败", "svc-route"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f.fail(tt.method, tt.path, true)
			defer f.fail(tt.method, tt.path, false)
			_, _, err := s.inspectRouteAuth(ctx, tt.routeID)
			expectApisixError(t, err, tt.want)
			_, err = s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: tt.routeID, Consumers: []string{}})
			expectApisixError(t, err, tt.want)
		})
	}
}

func TestApisixWhitelistErrorAndRollbackBranches(t *testing.T) {
	s, f := newApisixAdminFake(t)
	ctx := t.Context()
	keyAuth := map[string]any{"header": "X-API-KEY"}

	// 用户已在白名单中，直接返回当前路由。
	if _, err := s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "alice", Key: "k", KeyAuth: keyAuth}); err != nil {
		t.Fatalf("existing whitelist member = %v", err)
	}

	// 已存在但未配置 key-auth 的 Consumer 不可复用。
	f.setConsumer("dave", map[string]any{"username": "dave"})
	_, err := s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "dave", Key: "k", KeyAuth: keyAuth})
	expectApisixError(t, err, "未配置 key-auth")

	// 创建 Consumer 失败。
	f.fail(http.MethodPut, "/consumers/erin", true)
	_, err = s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "erin", Key: "k", KeyAuth: keyAuth})
	expectApisixError(t, err, "创建消费者失败")
	f.fail(http.MethodPut, "/consumers/erin", false)

	// 读取 Consumer 列表失败。
	f.fail(http.MethodGet, "/consumers", true)
	_, err = s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "frank", Key: "k", KeyAuth: keyAuth})
	expectApisixError(t, err, "获取消费者列表失败")
	_, err = s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: "r1", Consumers: []string{"alice"}, KeyAuth: keyAuth})
	expectApisixError(t, err, "获取消费者列表失败")
	f.fail(http.MethodGet, "/consumers", false)

	// 白名单更新失败，且回滚时无法确认授权状态：保留新建的 Consumer。
	f.fail(http.MethodPatch, "/routes/r1", true)
	nth := f.count(http.MethodGet, "/routes/r1")
	f.failFrom(http.MethodGet, "/routes/r1", nth+1)
	_, err = s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "grace", Key: "k", KeyAuth: keyAuth})
	expectApisixError(t, err, "无法确认授权状态，已保留消费者")
	f.failFrom(http.MethodGet, "/routes/r1", 0)

	// 回滚检查发现授权已生效：不删除 Consumer。
	f.fail(http.MethodPatch, "/routes/r1", false)
	f.setFailPatch(true)
	f.setFailedPatchPlugins(map[string]any{
		"key-auth":             map[string]any{"header": "X-API-KEY"},
		"consumer-restriction": map[string]any{"whitelist": []any{"alice", "heidi"}},
	})
	_, err = s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "heidi", Key: "k", KeyAuth: keyAuth})
	expectApisixError(t, err, "配置访问授权失败")
	if deleted := f.deletedUsers(); len(deleted) != 0 {
		t.Fatalf("consumer deleted despite effective ACL: %v", deleted)
	}
	f.setFailedPatchPlugins(nil)
	f.setRoutePlugins("r1", map[string]any{
		"key-auth":             map[string]any{"header": "X-API-KEY"},
		"consumer-restriction": map[string]any{"whitelist": []any{"alice"}},
	})

	// 回滚删除 Consumer 失败。
	f.fail(http.MethodDelete, "/consumers/ivan", true)
	_, err = s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "ivan", Key: "k", KeyAuth: keyAuth})
	expectApisixError(t, err, "回滚消费者失败")
	f.fail(http.MethodDelete, "/consumers/ivan", false)
	f.setFailPatch(false)

	// WhitelistCreate 的删除授权与配置授权失败。
	f.fail(http.MethodPatch, "/routes/r1", true)
	_, err = s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: "r1", Consumers: []string{}})
	expectApisixError(t, err, "删除访问授权失败")
	_, err = s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: "r1", Consumers: []string{"alice"}, KeyAuth: keyAuth})
	expectApisixError(t, err, "配置访问授权失败")
	f.fail(http.MethodPatch, "/routes/r1", false)

	// 最终回读路由失败。
	nth = f.count(http.MethodGet, "/routes/r1")
	f.failFrom(http.MethodGet, "/routes/r1", nth+1)
	_, err = s.WhitelistCreate(ctx, WhitelistCreateRequest{RouteID: "r1", Consumers: []string{"alice"}, KeyAuth: keyAuth})
	expectApisixError(t, err, "获取路由详情失败")
	f.failFrom(http.MethodGet, "/routes/r1", 0)
}

func TestApisixWhitelistRemainingValidation(t *testing.T) {
	s, f := newApisixAdminFake(t)
	ctx := t.Context()

	// WhitelistCreate 中已存在但未配置 key-auth 的 Consumer 不可授权。
	f.setConsumer("alice", map[string]any{"username": "alice"})
	_, err := s.WhitelistCreate(ctx, WhitelistCreateRequest{
		RouteID: "r1", Consumers: []string{"alice"}, KeyAuth: map[string]any{"header": "X-API-KEY"},
	})
	expectApisixError(t, err, "未配置 key-auth")

	// WhitelistUserCreate 中 key-auth 配置校验失败。
	_, err = s.WhitelistUserCreate(ctx, WhitelistUserCreateRequest{RouteID: "r1", Username: "alice", Key: "k"})
	expectApisixError(t, err, "key-auth 配置不能为空")

	// 直接调用 UnmarshalJSON 才能越过 json.Unmarshal 的顶层合法性校验。
	var req ConsumerKeyUpdateRequest
	if err := req.UnmarshalJSON([]byte(`{"key":"a"} {"key":"b"}`)); err == nil || !strings.Contains(err.Error(), "trailing json data") {
		t.Fatalf("trailing json = %v", err)
	}
	if metricsPluginEnabled(map[string]any{}) {
		t.Fatal("empty plugin map reported as enabled")
	}
}

func TestApisixMonitorConverterHeterogeneousBounds(t *testing.T) {
	fixture := func(n int) []byte {
		return []byte(fmt.Sprintf(`# TYPE process_start_time_seconds gauge
process_start_time_seconds 1000
# TYPE apisix_http_status counter
apisix_http_status{route="r1",code="200"} %d
apisix_http_status{route="r1",code="500"} %d
# TYPE apisix_http_latency histogram
apisix_http_latency_bucket{route="r1",type="request",le="10"} %d
apisix_http_latency_bucket{route="r1",type="request",le="50"} %d
apisix_http_latency_bucket{route="r1",type="request",le="+Inf"} %d
apisix_http_latency_sum{route="r1",type="request"} %d
apisix_http_latency_count{route="r1",type="request"} %d
apisix_http_latency_bucket{route="r2",type="request",le="20"} %d
apisix_http_latency_bucket{route="r2",type="request",le="100"} %d
apisix_http_latency_bucket{route="r2",type="request",le="+Inf"} %d
apisix_http_latency_sum{route="r2",type="request"} %d
apisix_http_latency_count{route="r2",type="request"} %d
`, 100*n, 50*n, 90*n, 100*n, 100*n, 1000*n, 100*n, 90*n, 100*n, 100*n, 1000*n, 100*n))
	}
	m := NewMonitorConverter(60 * time.Second)
	if _, _, err := m.Sample(fixture(1), time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	record, _, err := m.Sample(fixture(2), time.Unix(1010, 0))
	if err != nil || record == nil {
		t.Fatalf("second sample = %+v (%v)", record, err)
	}
	if record.Data.HTTP5xxPercent == nil || *record.Data.HTTP5xxPercent <= 0 {
		t.Fatalf("5xx ratio = %v", record.Data.HTTP5xxPercent)
	}
	if record.Data.P95LatencyMs != nil {
		t.Fatal("heterogeneous histogram bounds reported a P95")
	}
}

func TestNewServiceUsesCurrentSnapshot(t *testing.T) {
	baseline := config.Current()
	t.Cleanup(func() { config.Publish(baseline) })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"list": []any{}})
	}))
	defer upstream.Close()

	configured := *baseline
	apisixCfg := &config.ApisixConfig{AdminURL: upstream.URL}
	if configured.Apisix != nil {
		*apisixCfg = *configured.Apisix
		apisixCfg.AdminURL = upstream.URL
	}
	configured.Apisix = apisixCfg
	config.Publish(&configured)
	s, err := NewService(t.Context(), config.Current().Apisix)
	if err != nil || !s.CheckAvailability(t.Context()) {
		t.Fatalf("NewService = %+v (%v)", s, err)
	}

	unconfigured := *baseline
	unconfigured.Apisix = &config.ApisixConfig{}
	config.Publish(&unconfigured)
	if _, err := NewService(t.Context(), config.Current().Apisix); err == nil || !strings.Contains(err.Error(), "Apisix 未配置") {
		t.Fatalf("unconfigured NewService = %v", err)
	}
}
