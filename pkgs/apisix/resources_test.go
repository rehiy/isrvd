package apisix

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newResourceFixture(t *testing.T) (*Client, *[]routeCall) {
	t.Helper()
	calls := &[]routeCall{}
	created := map[string]bool{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, routeCall{method: r.Method, path: r.URL.RequestURI(), body: string(body)})
		var resp any
		switch {
		case r.URL.Path == "/consumers" && r.Method == http.MethodGet:
			resp = map[string]any{"list": []any{map[string]any{"value": map[string]any{
				"username": "alice", "desc": "main", "plugins": map[string]any{"key-auth": map[string]any{"key": "abcdefghijklmnop"}},
			}}}}
		case strings.HasPrefix(r.URL.Path, "/consumers/"):
			name := strings.TrimPrefix(r.URL.Path, "/consumers/")
			if r.Method == http.MethodPut {
				created[name] = true
			}
			// bob 在被创建前不存在，其余账号恒存在，便于覆盖创建的冲突与成功分支
			if name == "bob" && r.Method == http.MethodGet && !created[name] {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			resp = map[string]any{"value": map[string]any{
				"username": name, "plugins": map[string]any{"key-auth": map[string]any{"key": "original-key"}},
			}}
		case r.Method == http.MethodGet && (r.URL.Path == "/upstreams" || r.URL.Path == "/ssls" || r.URL.Path == "/plugin_configs" || r.URL.Path == "/global_rules"):
			resp = map[string]any{"list": []any{map[string]any{"value": map[string]any{"id": "1", "name": "one"}}}}
		default:
			resp = map[string]any{"value": map[string]any{"id": "1", "name": "one"}}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(upstream.Close)
	return NewClient(upstream.URL, "admin-fixture"), calls
}

func TestMaskAndUnmaskPlugins(t *testing.T) {
	plugins := map[string]any{
		"key-auth": map[string]any{
			"key":        "abcdefghijklmnop",
			"secret":     "abc",
			"password":   "ab",
			"username":   "中文用户名很长很长很长",
			"public_key": 1,
		},
		"other": "not-a-map",
	}
	maskConsumerPlugins(plugins)
	p := plugins["key-auth"].(map[string]any)
	if p["key"] != "abcde******nop" || p["secret"] != "a******c" || p["password"] != "******" || p["public_key"] != 1 {
		t.Fatalf("masked = %+v", p)
	}
	if p["username"] != "中文用户名******长很长" {
		t.Fatalf("rune-aware mask = %v", p["username"])
	}

	mixed := map[string]any{
		"key-auth":   map[string]any{"key": "a******p", "secret": "plain"},
		"other":      "not-a-map",
		"missing":    map[string]any{"key": "x******y"},
		"raw-scalar": map[string]any{"key": "x******y"},
	}
	unmaskPlugins(mixed, map[string]any{
		"key-auth":   map[string]any{"key": "original-key", "secret": "original-secret"},
		"raw-scalar": "not-a-map",
	})
	if mixed["key-auth"].(map[string]any)["key"] != "original-key" || mixed["missing"].(map[string]any)["key"] != "x******y" || mixed["raw-scalar"].(map[string]any)["key"] != "x******y" {
		t.Fatalf("mixed unmask = %+v", mixed)
	}
	patched := map[string]any{"key-auth": map[string]any{"key": "a******p", "secret": "plain"}}
	unmaskPlugins(patched, map[string]any{"key-auth": map[string]any{"key": "original-key", "secret": "original-secret"}})
	if patched["key-auth"].(map[string]any)["key"] != "original-key" || patched["key-auth"].(map[string]any)["secret"] != "plain" {
		t.Fatalf("unmasked = %+v", patched)
	}
	emptyRaw := map[string]any{"key-auth": map[string]any{"key": "a******p"}}
	unmaskPlugins(emptyRaw, map[string]any{"key-auth": map[string]any{"key": ""}})
	if emptyRaw["key-auth"].(map[string]any)["key"] != "a******p" {
		t.Fatal("empty raw value replaced the mask")
	}
}

func TestConsumerLifecycle(t *testing.T) {
	c, calls := newResourceFixture(t)
	list, err := c.ConsumerList(t.Context())
	if err != nil || len(list) != 1 || list[0].Plugins["key-auth"].(map[string]any)["key"] != "abcde******nop" {
		t.Fatalf("ConsumerList = %+v (%v)", list, err)
	}
	raw, err := c.ConsumerRaw(t.Context(), "alice")
	if err != nil || raw.Plugins["key-auth"].(map[string]any)["key"] != "original-key" {
		t.Fatalf("ConsumerRaw = %+v (%v)", raw, err)
	}
	if err := c.ConsumerUpdate(t.Context(), "alice", "updated", map[string]any{"key-auth": map[string]any{"key": "a******p"}}); err != nil {
		t.Fatal(err)
	}
	if last := (*calls)[len(*calls)-1]; last.method != http.MethodPut || !strings.Contains(last.body, "original-key") || !strings.Contains(last.body, `"desc":"updated"`) {
		t.Fatalf("update body = %+v", last)
	}
	if err := c.ConsumerUpdate(t.Context(), "alice", "empty", nil); err != nil {
		t.Fatal(err)
	}

	created, err := c.ConsumerCreate(t.Context(), "bob", "auto", nil)
	if err != nil || created.Username != "bob" {
		t.Fatalf("ConsumerCreate = %+v (%v)", created, err)
	}
	key := created.Plugins["key-auth"].(map[string]any)["key"].(string)
	if !strings.Contains(key, "******") {
		t.Fatalf("generated key not masked: %q", key)
	}
	last := (*calls)[len(*calls)-1]
	var put map[string]any
	if err := json.Unmarshal([]byte(last.body), &put); err != nil {
		t.Fatal(err)
	}
	generated := put["plugins"].(map[string]any)["key-auth"].(map[string]any)["key"].(string)
	if len(generated) != 32 || generated == key {
		t.Fatalf("generated key = %q, masked = %q", generated, key)
	}
	before := len(*calls)
	if _, err := c.ConsumerCreate(t.Context(), "bob", "custom", map[string]any{"jwt-auth": map[string]any{"secret": "plain"}}); !errors.Is(err, ErrConsumerExists) {
		t.Fatalf("duplicate create = %v, want ErrConsumerExists", err)
	}
	for _, call := range (*calls)[before:] {
		if call.method != http.MethodGet {
			t.Fatalf("duplicate create wrote upstream: %+v", call)
		}
	}
	if _, err := c.ConsumerCreate(t.Context(), "alice", "", nil); !errors.Is(err, ErrConsumerExists) {
		t.Fatalf("existing alice create = %v, want ErrConsumerExists", err)
	}
	if _, err := c.ConsumerCreate(t.Context(), "bad/name", "", nil); !errors.Is(err, ErrConsumerKeyInvalid) {
		t.Fatalf("invalid name create = %v, want ErrConsumerKeyInvalid", err)
	}
	if err := c.ConsumerDelete(t.Context(), "bob"); err != nil {
		t.Fatal(err)
	}
	if last := (*calls)[len(*calls)-1]; last.method != http.MethodDelete || last.path != "/consumers/bob" {
		t.Fatalf("delete = %+v", last)
	}

	failing := newRouteFixture(t, http.StatusBadRequest)
	if _, err := failing.client.ConsumerCreate(t.Context(), "x", "", nil); err == nil {
		t.Fatal("failed create returned a consumer")
	}
	if err := failing.client.ConsumerUpdate(t.Context(), "x", "", nil); err == nil {
		t.Fatal("failed update accepted")
	}
}

func TestHasUpstreamNodesAndBodies(t *testing.T) {
	for _, tt := range []struct {
		nodes any
		want  bool
	}{
		{[]any{map[string]any{}}, true}, {[]any{}, false},
		{[]map[string]any{{"host": "a"}}, true}, {[]map[string]any{}, false},
		{map[string]any{"a": 1}, true}, {map[string]any{}, false},
		{map[string]int{"a": 1}, true}, {map[string]int{}, false},
		{map[string]float64{"a": 1}, true}, {map[string]float64{}, false},
		{nil, false}, {"host:80", false},
	} {
		if got := HasUpstreamNodes(tt.nodes); got != tt.want {
			t.Fatalf("HasUpstreamNodes(%v) = %v", tt.nodes, got)
		}
	}
	full := buildUpstreamBody(Upstream{
		Name: "api", Type: "roundrobin", Nodes: map[string]int{"a": 1}, Desc: "desc",
		HashOn: "vars", Key: "uri", Scheme: "https", PassHost: "rewrite", UpstreamHost: "api.example",
		Retries: 2, RetryTimeout: 5, Timeout: map[string]any{"connect": 1},
	})
	if len(full) != 12 || full["nodes"] == nil || full["timeout"] == nil || full["upstream_host"] != "api.example" {
		t.Fatalf("full upstream body = %+v", full)
	}
	if sparse := buildUpstreamBody(Upstream{Name: "api", Type: "roundrobin"}); len(sparse) != 3 {
		t.Fatalf("sparse upstream body = %+v", sparse)
	}
	status := 0
	ssl := buildSSLBody(SSL{Snis: []string{"a.example"}, Cert: "cert", Key: "key", Status: &status})
	if len(ssl) != 4 || ssl["status"] != 0 {
		t.Fatalf("ssl body = %+v", ssl)
	}
	if empty := buildSSLBody(SSL{}); len(empty) != 0 {
		t.Fatalf("empty ssl body = %+v", empty)
	}
	if body := buildPluginConfigBody(PluginConfig{Desc: "d"}); body["desc"] != "d" || body["plugins"] == nil {
		t.Fatalf("plugin config body = %+v", body)
	}
}

func TestResourceCRUD(t *testing.T) {
	c, calls := newResourceFixture(t)
	checks := []func() error{
		func() error { _, err := c.UpstreamList(t.Context()); return err },
		func() error { _, err := c.UpstreamInspect(t.Context(), "1"); return err },
		func() error {
			_, err := c.UpstreamCreate(t.Context(), Upstream{Name: "api", Type: "roundrobin"})
			return err
		},
		func() error { _, err := c.UpstreamUpdate(t.Context(), "1", Upstream{Name: "api"}); return err },
		func() error { return c.UpstreamDelete(t.Context(), "1") },
		func() error { _, err := c.SSLList(t.Context()); return err },
		func() error { _, err := c.SSLInspect(t.Context(), "1"); return err },
		func() error { _, err := c.SSLCreate(t.Context(), SSL{Snis: []string{"a.example"}}); return err },
		func() error { _, err := c.SSLUpdate(t.Context(), "1", SSL{Cert: "cert"}); return err },
		func() error { return c.SSLDelete(t.Context(), "1") },
		func() error { _, err := c.PluginConfigList(t.Context()); return err },
		func() error { _, err := c.PluginConfigCreate(t.Context(), PluginConfig{ID: "1"}); return err },
		func() error { _, err := c.PluginConfigUpdate(t.Context(), "1", PluginConfig{}); return err },
		func() error { return c.PluginConfigDelete(t.Context(), "1") },
		func() error { _, err := c.GlobalRuleList(t.Context()); return err },
		func() error {
			return c.GlobalRuleSave(t.Context(), "1", map[string]any{"limit-count": map[string]any{}})
		},
		func() error { return c.GlobalRuleDelete(t.Context(), "1") },
	}
	for i, fn := range checks {
		if err := fn(); err != nil {
			t.Fatalf("check %d: %v", i, err)
		}
	}
	if len(*calls) != len(checks) {
		t.Fatalf("calls = %d, want %d", len(*calls), len(checks))
	}
	wantMethods := []string{
		http.MethodGet, http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete,
		http.MethodGet, http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete,
		http.MethodGet, http.MethodPut, http.MethodPut, http.MethodDelete,
		http.MethodGet, http.MethodPut, http.MethodDelete,
	}
	for i, call := range *calls {
		if call.method != wantMethods[i] {
			t.Fatalf("call %d = %+v, want method %s", i, call, wantMethods[i])
		}
	}
	if !strings.Contains((*calls)[15].body, "limit-count") {
		t.Fatalf("global rule body = %+v", (*calls)[15])
	}
}
