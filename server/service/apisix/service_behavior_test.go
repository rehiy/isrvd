package apisix

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"isrvd/pkgs/apisix"
	"isrvd/server/config"
)

type apisixAdminFake struct {
	mu                 sync.Mutex
	routes             map[string]map[string]any
	consumers          map[string]map[string]any
	patches            int
	deleted            []string
	failPatch          bool
	failedPatchPlugins map[string]any
	globalRules        map[string]map[string]any
	saves              int
	failPaths          map[string]bool
	failPrefixes       map[string]bool
	failAfter          map[string]int
	hits               map[string]int
	pluginConfigs      map[string]map[string]any
	services           map[string]map[string]any
	pluginCatalog      map[string]any
}

func newApisixAdminFake(t *testing.T) (*Service, *apisixAdminFake) {
	t.Helper()
	f := &apisixAdminFake{
		routes: map[string]map[string]any{
			"r1": {"id": "r1", "name": "main", "plugins": map[string]any{
				"key-auth":             map[string]any{"header": "X-API-KEY"},
				"consumer-restriction": map[string]any{"whitelist": []any{"alice"}},
			}},
		},
		consumers: map[string]map[string]any{
			"alice": {"username": "alice", "plugins": map[string]any{"key-auth": map[string]any{"key": "original-key"}}},
		},
		globalRules:   map[string]map[string]any{},
		failPaths:     map[string]bool{},
		failPrefixes:  map[string]bool{},
		failAfter:     map[string]int{},
		hits:          map[string]int{},
		pluginConfigs: map[string]map[string]any{},
		services:      map[string]map[string]any{},
		pluginCatalog: map[string]any{"key-auth": map[string]any{"type": "auth"}},
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		path := r.URL.Path
		key := r.Method + " " + path
		f.hits[key]++
		injected := f.failPaths[key] || (f.failAfter[key] > 0 && f.hits[key] > f.failAfter[key])
		for prefix, on := range f.failPrefixes {
			if on && strings.HasPrefix(key, prefix) {
				injected = true
			}
		}
		if injected {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error_msg":"injected failure"}`)
			return
		}
		var resp any = map[string]any{"value": map[string]any{"id": "1"}}
		switch {
		case path == "/plugins":
			resp = f.pluginCatalog
		case path == "/routes" && r.Method == http.MethodGet:
			list := []any{}
			for _, route := range f.routes {
				list = append(list, map[string]any{"value": route})
			}
			resp = map[string]any{"list": list}
		case path == "/consumers" && r.Method == http.MethodGet:
			list := []any{}
			for _, consumer := range f.consumers {
				list = append(list, map[string]any{"value": consumer})
			}
			resp = map[string]any{"list": list}
		case strings.HasPrefix(path, "/routes/"):
			id := strings.TrimPrefix(path, "/routes/")
			switch r.Method {
			case http.MethodGet, http.MethodPatch:
				if r.Method == http.MethodPatch {
					f.patches++
					if f.failPatch {
						if f.failedPatchPlugins != nil && f.routes[id] != nil {
							f.routes[id]["plugins"] = f.failedPatchPlugins
						}
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if plugins, ok := payload["plugins"].(map[string]any); ok {
						route := f.routes[id]
						if route == nil {
							route = map[string]any{"id": id}
							f.routes[id] = route
						}
						merged := map[string]any{}
						for k, v := range route["plugins"].(map[string]any) {
							if v != nil {
								merged[k] = v
							}
						}
						for k, v := range plugins {
							if v == nil {
								delete(merged, k)
							} else {
								merged[k] = v
							}
						}
						route["plugins"] = merged
					}
				}
				if route := f.routes[id]; route != nil {
					resp = map[string]any{"value": route}
				} else {
					resp = map[string]any{"value": map[string]any{"id": id}}
				}
			}
		case strings.HasPrefix(path, "/consumers/"):
			username := strings.TrimPrefix(path, "/consumers/")
			switch r.Method {
			case http.MethodGet:
				if consumer := f.consumers[username]; consumer != nil {
					resp = map[string]any{"value": consumer}
				} else {
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, `{"error_msg":"failed to find consumer"}`)
					return
				}
			case http.MethodPut:
				consumer := map[string]any{"username": username, "desc": payload["desc"]}
				if plugins, ok := payload["plugins"].(map[string]any); ok {
					consumer["plugins"] = plugins
				}
				f.consumers[username] = consumer
			case http.MethodDelete:
				delete(f.consumers, username)
				f.deleted = append(f.deleted, username)
			}
		case path == "/ssls" || strings.HasPrefix(path, "/ssls/"):
			ssl := map[string]any{"id": "ssl-1", "snis": []string{"example.test"}, "cert": "fixture cert", "key": "fixture key"}
			if path == "/ssls" && r.Method == http.MethodGet {
				resp = map[string]any{"list": []any{map[string]any{"value": ssl}}}
			} else {
				resp = map[string]any{"value": ssl}
			}
		case strings.HasPrefix(path, "/plugin_configs/"):
			id := strings.TrimPrefix(path, "/plugin_configs/")
			if plugins := f.pluginConfigs[id]; plugins != nil {
				resp = map[string]any{"value": map[string]any{"id": id, "plugins": plugins}}
			}
		case strings.HasPrefix(path, "/services/"):
			id := strings.TrimPrefix(path, "/services/")
			if plugins := f.services[id]; plugins != nil {
				resp = map[string]any{"value": map[string]any{"id": id, "plugins": plugins}}
			}
		case path == "/global_rules" && r.Method == http.MethodGet:
			list := []any{}
			for id, plugins := range f.globalRules {
				list = append(list, map[string]any{"value": map[string]any{"id": id, "plugins": plugins}})
			}
			resp = map[string]any{"list": list}
		case strings.HasPrefix(path, "/global_rules/") && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
			id := strings.TrimPrefix(path, "/global_rules/")
			if r.Method == http.MethodDelete {
				delete(f.globalRules, id)
			} else if plugins, ok := payload["plugins"].(map[string]any); ok {
				f.globalRules[id] = plugins
				f.saves++
			}
		case r.Method == http.MethodGet && strings.HasSuffix(path, "s"):
			resp = map[string]any{"list": []any{map[string]any{"value": map[string]any{"id": "1", "name": "one"}}}}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(upstream.Close)
	s, err := NewServiceWithConfig(t.Context(), &config.ApisixConfig{AdminURL: upstream.URL, AdminKey: "admin-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	return s, f
}

func (f *apisixAdminFake) fail(method, path string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failPaths[method+" "+path] = on
}

func (f *apisixAdminFake) failMatching(prefix string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failPrefixes[prefix] = on
}

func (f *apisixAdminFake) failFrom(method, path string, nth int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failAfter[method+" "+path] = nth
}

func (f *apisixAdminFake) count(method, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[method+" "+path]
}

// 以下 helper 让测试侧与持有 f.mu 的 HTTP handler 通过同一把锁交换状态。
func (f *apisixAdminFake) setRoute(id string, route map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routes[id] = route
}

func (f *apisixAdminFake) setRoutePlugins(id string, plugins map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.routes[id] == nil {
		f.routes[id] = map[string]any{"id": id}
	}
	f.routes[id]["plugins"] = plugins
}

func (f *apisixAdminFake) routePlugins(id string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	plugins, _ := f.routes[id]["plugins"].(map[string]any)
	return maps.Clone(plugins)
}

func (f *apisixAdminFake) setConsumer(username string, consumer map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.consumers[username] = consumer
}

func (f *apisixAdminFake) consumer(username string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.consumers[username])
}

func (f *apisixAdminFake) setPluginConfig(id string, plugins map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pluginConfigs[id] = plugins
}

func (f *apisixAdminFake) deletePluginConfigField(id, field string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.pluginConfigs[id], field)
}

func (f *apisixAdminFake) setService(id string, plugins map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.services[id] = plugins
}

func (f *apisixAdminFake) setPluginCatalogEntry(name string, meta any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pluginCatalog[name] = meta
}

func (f *apisixAdminFake) setGlobalRule(id string, plugins map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.globalRules[id] = plugins
}

func (f *apisixAdminFake) clearGlobalRule(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.globalRules, id)
}

func (f *apisixAdminFake) globalRule(id string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.globalRules[id])
}

func (f *apisixAdminFake) globalRuleCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.globalRules)
}

func (f *apisixAdminFake) savesCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saves
}

func (f *apisixAdminFake) patchesCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.patches
}

func (f *apisixAdminFake) deletedUsers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.deleted)
}

func (f *apisixAdminFake) setFailPatch(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failPatch = on
}

func (f *apisixAdminFake) setFailedPatchPlugins(plugins map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failedPatchPlugins = plugins
}

func TestApisixServiceLifecycleAndCRUD(t *testing.T) {
	if _, err := NewServiceWithConfig(t.Context(), &config.ApisixConfig{}); err == nil || !strings.Contains(err.Error(), "Apisix 未配置") {
		t.Fatalf("missing admin URL = %v", err)
	}
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	if _, err := NewServiceWithConfig(t.Context(), &config.ApisixConfig{AdminURL: closed.URL}); err == nil || !strings.Contains(err.Error(), "Apisix 不可达") {
		t.Fatalf("unreachable admin = %v", err)
	}
	s, _ := newApisixAdminFake(t)
	if !s.CheckAvailability(t.Context()) || (&Service{}).CheckAvailability(t.Context()) {
		t.Fatal("availability mismatch")
	}
	checks := []func() error{
		func() error { _, err := s.PluginList(t.Context()); return err },
		func() error { _, err := s.RouteList(t.Context()); return err },
		func() error { _, err := s.RouteInspect(t.Context(), "r1"); return err },
		func() error {
			_, err := s.RouteCreate(t.Context(), apisix.Route{Name: "new", URIs: []string{"/new"}})
			return err
		},
		func() error {
			_, err := s.RouteUpdate(t.Context(), "r1", apisix.Route{Name: "updated", URIs: []string{"/updated"}})
			return err
		},
		func() error { return s.RouteStatusPatch(t.Context(), "r1", 0) },
		func() error { return s.RouteDelete(t.Context(), "r1") },
		func() error { _, err := s.SSLList(t.Context()); return err },
		func() error { _, err := s.SSLInspect(t.Context(), "1"); return err },
		func() error {
			_, err := s.SSLCreate(t.Context(), apisix.SSL{Snis: []string{"a.example"}, Cert: "cert-pem", Key: "key-pem"})
			return err
		},
		func() error {
			_, err := s.SSLUpdate(t.Context(), "1", apisix.SSL{Snis: []string{"a.example"}, Cert: "cert-pem", Key: "key-pem"})
			return err
		},
		func() error { return s.SSLDelete(t.Context(), "1") },
		func() error { _, err := s.UpstreamList(t.Context()); return err },
		func() error { _, err := s.UpstreamInspect(t.Context(), "1"); return err },
		func() error {
			_, err := s.UpstreamCreate(t.Context(), apisix.Upstream{Name: "api", Type: "roundrobin", Nodes: map[string]int{"127.0.0.1:80": 1}})
			return err
		},
		func() error {
			_, err := s.UpstreamUpdate(t.Context(), "1", apisix.Upstream{Name: "api", Type: "roundrobin", Nodes: map[string]int{"127.0.0.1:80": 1}})
			return err
		},
		func() error { return s.UpstreamDelete(t.Context(), "1") },
		func() error { _, err := s.PluginConfigList(t.Context()); return err },
		func() error { _, err := s.PluginConfigInspect(t.Context(), "1"); return err },
		func() error {
			_, err := s.PluginConfigCreate(t.Context(), apisix.PluginConfig{ID: "1", Plugins: map[string]any{"limit-count": map[string]any{}}})
			return err
		},
		func() error {
			_, err := s.PluginConfigUpdate(t.Context(), "1", apisix.PluginConfig{Plugins: map[string]any{"limit-count": map[string]any{}}})
			return err
		},
		func() error { return s.PluginConfigDelete(t.Context(), "1") },
		func() error { _, err := s.ConsumerList(t.Context()); return err },
		func() error {
			_, err := s.ConsumerCreate(t.Context(), "bob", "desc", map[string]any{"key-auth": map[string]any{"key": "k"}})
			return err
		},
		func() error {
			return s.ConsumerUpdate(t.Context(), "alice", "desc", map[string]any{"key-auth": map[string]any{"key": "updated-key"}})
		},
		func() error { return s.ConsumerDelete(t.Context(), "bob") },
		func() error { _, err := s.ConsumerKeyInspect(t.Context(), "alice"); return err },
		func() error { _, err := s.MetricsStatus(t.Context()); return err },
	}
	for i, fn := range checks {
		if err := fn(); err != nil {
			t.Fatalf("check %d: %v", i, err)
		}
	}
	if got := MetricsURL(&config.ApisixConfig{AdminURL: "http://apisix:9180"}); got == "" {
		t.Fatal("MetricsURL should derive from admin URL")
	}
	if got := MetricsURL(nil); got != "" {
		t.Fatalf("nil MetricsURL = %q", got)
	}
}

func TestSSLResponsesOmitPrivateKey(t *testing.T) {
	s, _ := newApisixAdminFake(t)
	ctx := t.Context()
	assertPublic := func(ssl *apisix.SSL, err error) {
		t.Helper()
		if err != nil || ssl == nil || ssl.Key != "" || ssl.Cert != "fixture cert" {
			t.Fatalf("certificate response did not preserve only public fields: %v", err)
		}
	}
	list, err := s.SSLList(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("unexpected certificate list: %v", err)
	}
	assertPublic(&list[0], nil)
	assertPublic(s.SSLInspect(ctx, "ssl-1"))
	assertPublic(s.SSLCreate(ctx, apisix.SSL{Snis: []string{"example.test"}, Cert: "fixture cert", Key: "fixture key"}))
	assertPublic(s.SSLUpdate(ctx, "ssl-1", apisix.SSL{Snis: []string{"example.test"}}))
}

func TestConsumerCreateSerializesSameName(t *testing.T) {
	s, f := newApisixAdminFake(t)
	const name = "concurrent"
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			_, err := s.ConsumerCreate(t.Context(), name, "", nil)
			results <- err
		}()
	}
	close(start)
	created, conflicts := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			created++
		case errors.Is(err, apisix.ErrConsumerExists):
			conflicts++
		default:
			t.Fatalf("unexpected create result: %v", err)
		}
	}
	if created != 1 || conflicts != 1 || f.count(http.MethodPut, "/consumers/"+name) != 1 {
		t.Fatalf("created=%d, conflicts=%d, writes=%d", created, conflicts, f.count(http.MethodPut, "/consumers/"+name))
	}
}

func TestApisixWhitelistHelpers(t *testing.T) {
	if err := requireKeyAuth(apisix.Consumer{Username: "bob"}, &apisix.RouteAuthInfo{}); err == nil || !strings.Contains(err.Error(), "未配置 key-auth") {
		t.Fatalf("requireKeyAuth = %v", err)
	}
	if err := requireKeyAuth(apisix.Consumer{Username: "bob"}, &apisix.RouteAuthInfo{ManagedElsewhere: true}); err != nil {
		t.Fatalf("managed elsewhere = %v", err)
	}
	if err := requireKeyAuth(apisix.Consumer{Plugins: map[string]any{"key-auth": map[string]any{}}}, &apisix.RouteAuthInfo{}); err != nil {
		t.Fatalf("key-auth consumer = %v", err)
	}
	if err := validateKeyAuth(nil, &apisix.RouteAuthInfo{}); err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("empty key-auth = %v", err)
	}
	if err := validateKeyAuth(map[string]any{"header": "  "}, &apisix.RouteAuthInfo{}); err == nil {
		t.Fatal("blank header accepted")
	}
	if err := validateKeyAuth(map[string]any{"header": "X-API-KEY"}, &apisix.RouteAuthInfo{}); err != nil {
		t.Fatalf("valid key-auth = %v", err)
	}
	if err := validateKeyAuth(nil, &apisix.RouteAuthInfo{ManagedElsewhere: true}); err != nil {
		t.Fatalf("managed elsewhere key-auth = %v", err)
	}
}

func TestApisixWhitelistFlows(t *testing.T) {
	s, f := newApisixAdminFake(t)
	if _, err := s.WhitelistList(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WhitelistCreate(t.Context(), WhitelistCreateRequest{}); err == nil || !strings.Contains(err.Error(), "路由 ID 不能为空") {
		t.Fatalf("empty route id = %v", err)
	}
	if _, err := s.WhitelistCreate(t.Context(), WhitelistCreateRequest{RouteID: "r1"}); err == nil || !strings.Contains(err.Error(), "授权用户不能为空") {
		t.Fatalf("nil consumers = %v", err)
	}
	if _, err := s.WhitelistCreate(t.Context(), WhitelistCreateRequest{RouteID: "r1", Consumers: []string{" "}, KeyAuth: map[string]any{"header": "X-API-KEY"}}); err == nil || !strings.Contains(err.Error(), "授权用户不能为空") {
		t.Fatalf("blank consumers = %v", err)
	}
	if _, err := s.WhitelistCreate(t.Context(), WhitelistCreateRequest{RouteID: "r1", Consumers: []string{"alice"}}); err == nil || !strings.Contains(err.Error(), "key-auth 配置不能为空") {
		t.Fatalf("missing key-auth = %v", err)
	}
	if _, err := s.WhitelistCreate(t.Context(), WhitelistCreateRequest{RouteID: "r1", Consumers: []string{"ghost"}, KeyAuth: map[string]any{"header": "X-API-KEY"}}); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("unknown consumer = %v", err)
	}
	route, err := s.WhitelistCreate(t.Context(), WhitelistCreateRequest{
		RouteID: "r1", Consumers: []string{" alice ", "alice", ""}, KeyAuth: map[string]any{"header": "X-API-KEY"},
	})
	if err != nil || route.ID != "r1" || f.patchesCount() != 1 {
		t.Fatalf("WhitelistCreate = %+v (%v), patches = %d", route, err, f.patchesCount())
	}
	plugins := f.routePlugins("r1")
	if plugins["consumer-restriction"].(map[string]any)["whitelist"].([]any)[0] != "alice" {
		t.Fatalf("merged plugins = %+v", plugins)
	}
	route, err = s.WhitelistCreate(t.Context(), WhitelistCreateRequest{RouteID: "r1", Consumers: []string{}})
	if err != nil || route.ID != "r1" || f.patchesCount() != 2 {
		t.Fatalf("WhitelistCreate delete = %+v (%v)", route, err)
	}
	if _, ok := f.routePlugins("r1")["consumer-restriction"]; ok {
		t.Fatal("authorization plugin was not removed")
	}

	created, err := s.WhitelistUserCreate(t.Context(), WhitelistUserCreateRequest{RouteID: "r1", Username: "bob", Key: "new-key", KeyAuth: map[string]any{"header": "X-API-KEY"}})
	if err != nil || created.ID != "r1" || f.consumer("bob") == nil {
		t.Fatalf("WhitelistUserCreate = %+v (%v)", created, err)
	}
	if _, err := s.WhitelistUserCreate(t.Context(), WhitelistUserCreateRequest{RouteID: "r1", Username: "bob", Key: "unused", KeyAuth: map[string]any{"header": "X-API-KEY"}}); err != nil {
		t.Fatal(err)
	}
	f.setFailPatch(true)
	if _, err := s.WhitelistUserCreate(t.Context(), WhitelistUserCreateRequest{RouteID: "r1", Username: "carol", Key: "k", KeyAuth: map[string]any{"header": "X-API-KEY"}}); err == nil {
		t.Fatal("patch failure accepted")
	}
	deleted := f.deletedUsers()
	if len(deleted) == 0 || deleted[len(deleted)-1] != "carol" {
		t.Fatalf("new consumer was not rolled back: %v", deleted)
	}
	f.setFailPatch(false)
	if _, err := s.WhitelistUserCreate(t.Context(), WhitelistUserCreateRequest{}); err == nil {
		t.Fatal("empty request accepted")
	}
	// 未知路由返回默认详情，认证/授权来源分析也应成功。
	unknown, info, err := s.inspectRouteAuth(t.Context(), "missing")
	if err != nil || unknown == nil || unknown.ID != "missing" || info == nil || info.ACLInherited || info.ManagedElsewhere {
		t.Fatalf("unknown route inspect = %+v / %+v (%v)", unknown, info, err)
	}
}
