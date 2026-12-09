package apisix

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

type routeCall struct {
	method, path, body string
}

type routeFixture struct {
	client *Client
	calls  *[]routeCall
	state  map[string]any
}

func newRouteFixture(t *testing.T, status int) *routeFixture {
	t.Helper()
	f := &routeFixture{calls: &[]routeCall{}, state: map[string]any{}}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*f.calls = append(*f.calls, routeCall{method: r.Method, path: r.URL.RequestURI(), body: string(body)})
		if r.Header.Get("X-API-KEY") != "admin-fixture" {
			t.Errorf("missing admin key: %q", r.Header.Get("X-API-KEY"))
		}
		if status != 0 {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "{}")
			return
		}
		var resp any
		switch {
		case r.URL.Path == "/routes" && r.Method == http.MethodGet:
			resp = map[string]any{"list": []any{
				map[string]any{"value": map[string]any{"id": "1", "name": "with-acl", "plugins": map[string]any{"consumer-restriction": map[string]any{"whitelist": []any{"alice", 42, "bob"}}}}},
				map[string]any{"value": map[string]any{"id": "2", "name": "no-acl"}},
			}}
		case r.URL.Path == "/plugins":
			resp = map[string]any{"jwt-auth": map[string]any{"type": "auth"}, "limit-count": map[string]any{"type": "traffic"}}
		case r.URL.Path == "/plugin_configs/pc-1":
			resp = map[string]any{"value": map[string]any{"plugins": map[string]any{"jwt-auth": map[string]any{}, "consumer-restriction": map[string]any{"whitelist": []any{"shared"}}}}}
		case r.URL.Path == "/services/svc-1":
			resp = map[string]any{"value": map[string]any{"plugins": map[string]any{"key-auth": map[string]any{}}}}
		case strings.HasPrefix(r.URL.Path, "/routes/"):
			if f.state["route"] != nil {
				resp = map[string]any{"value": f.state["route"]}
			} else {
				resp = map[string]any{"value": map[string]any{"id": "1", "name": "old", "methods": []any{"GET"}, "labels": map[string]any{"team": "ops"}, "plugins": map[string]any{"key-auth": map[string]any{"key": "old"}, "consumer-restriction": map[string]any{"whitelist": []any{"old"}, "blacklist": []any{"blocked"}}}, "create_time": 1, "update_time": 2}}
			}
		default:
			resp = map[string]any{"value": map[string]any{"id": "1"}}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(upstream.Close)
	f.client = NewClient(upstream.URL, "admin-fixture")
	return f
}

func TestBuildRouteBody(t *testing.T) {
	full := buildRouteBody(Route{
		Name: "api", Desc: "desc", Status: 1, Priority: 10, EnableWebsocket: true,
		URI: "/single", URIs: []string{"/a", "/b"}, Host: "single.example", Hosts: []string{"a.example", "b.example"},
		PluginConfigID: "pc-1", ServiceID: "svc-1", UpstreamID: "up-1", Upstream: map[string]any{"nodes": 1},
		Plugins: map[string]any{"key-auth": map[string]any{}}, Timeout: &RouteTimeout{Connect: 1},
	})
	if full["name"] != "api" || full["desc"] != "desc" || full["status"] != 1 || full["priority"] != 10 || full["enable_websocket"] != true || full["uris"] == nil || full["hosts"] == nil || full["plugin_config_id"] != "pc-1" || full["upstream_id"] != "up-1" || full["timeout"] == nil || full["plugins"] == nil {
		t.Fatalf("full body = %+v", full)
	}
	if _, ok := full["uri"]; ok {
		t.Fatal("uri must not shadow uris")
	}
	if _, ok := full["upstream"]; ok {
		t.Fatal("upstream must not shadow upstream_id")
	}
	sparse := buildRouteBody(Route{URI: "/single", Host: "host.example", Upstream: map[string]any{"nodes": 2}, Timeout: &RouteTimeout{Read: 3}})
	if sparse["uri"] != "/single" || sparse["host"] != "host.example" || sparse["upstream"] == nil || sparse["timeout"] == nil || sparse["desc"] != nil || sparse["plugins"] != nil || sparse["enable_websocket"] != nil {
		t.Fatalf("sparse body = %+v", sparse)
	}
	empty := buildRouteBody(Route{})
	if len(empty) != 3 || empty["name"] != "" || empty["status"] != 0 {
		t.Fatalf("empty body = %+v", empty)
	}
}

func TestPluginReplacementAndWhitelist(t *testing.T) {
	got := pluginReplacement(map[string]any{
		"whitelist": []any{"old"}, "_meta": map[string]any{"disable": true, "extra": 1}, "stale": "value",
	}, map[string]any{"whitelist": []string{"new"}, "_meta": map[string]any{"disable": false}})
	if got["stale"] != nil || !reflect.DeepEqual(got["whitelist"], []string{"new"}) {
		t.Fatalf("replacement = %+v", got)
	}
	meta := got["_meta"].(map[string]any)
	if meta["extra"] != nil || meta["disable"] != false {
		t.Fatalf("nested replacement = %+v", meta)
	}
	if standalone := pluginReplacement(nil, map[string]any{"a": 1}); standalone["a"] != 1 || len(standalone) != 1 {
		t.Fatalf("standalone = %+v", standalone)
	}
	if got := RouteWhitelist(nil); len(got) != 0 {
		t.Fatalf("nil route whitelist = %v", got)
	}
	if got := RouteWhitelist(&Route{Plugins: map[string]any{"consumer-restriction": map[string]any{"whitelist": []any{"a", 1}}}}); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("whitelist = %v", got)
	}
}

func TestRouteCRUD(t *testing.T) {
	f := newRouteFixture(t, 0)
	routes, err := f.client.RouteList(t.Context())
	if err != nil || len(routes) != 2 || routes[0].Name != "with-acl" {
		t.Fatalf("RouteList = %+v (%v)", routes, err)
	}
	inspect, err := f.client.RouteInspect(t.Context(), "route 1")
	if err != nil || inspect.ID != "1" || inspect.CreateTime != 1 {
		t.Fatalf("RouteInspect = %+v (%v)", inspect, err)
	}
	if last := (*f.calls)[len(*f.calls)-1]; last.path != "/routes/route%201" {
		t.Fatalf("escaped path = %+v", last)
	}
	created, err := f.client.RouteCreate(t.Context(), Route{Name: "new", URIs: []string{"/x"}, Status: 1})
	if err != nil || created.ID != "1" {
		t.Fatalf("RouteCreate = %+v (%v)", created, err)
	}
	updated, err := f.client.RouteUpdate(t.Context(), "1", Route{Name: "new", Status: 1, Plugins: map[string]any{"key-auth": map[string]any{"key": "fresh"}}})
	if err != nil || updated.ID != "1" {
		t.Fatalf("RouteUpdate = %+v (%v)", updated, err)
	}
	var putBody map[string]any
	for _, call := range *f.calls {
		if call.method == http.MethodPut {
			if err := json.Unmarshal([]byte(call.body), &putBody); err != nil {
				t.Fatal(err)
			}
		}
	}
	if putBody == nil || putBody["methods"] == nil || putBody["labels"] == nil || putBody["create_time"] != nil || putBody["update_time"] != nil || putBody["name"] != "new" || putBody["plugins"] == nil {
		t.Fatalf("update body dropped unmanaged fields: %+v", putBody)
	}
	if err := f.client.RouteStatusPatch(t.Context(), "1", 0); err != nil {
		t.Fatal(err)
	}
	if err := f.client.RouteDelete(t.Context(), "1"); err != nil {
		t.Fatal(err)
	}
	last := (*f.calls)[len(*f.calls)-1]
	if last.method != http.MethodDelete || last.path != "/routes/1" {
		t.Fatalf("delete call = %+v", last)
	}
}

func TestRouteWhitelistInspectAndAuth(t *testing.T) {
	f := newRouteFixture(t, 0)
	acl, err := f.client.RouteWhitelistInspect(t.Context())
	if err != nil || len(acl) != 1 || !reflect.DeepEqual(acl[0].Consumers, []string{"alice", "bob"}) {
		t.Fatalf("RouteWhitelistInspect = %+v (%v)", acl, err)
	}

	info, err := f.client.RouteAuthInspect(t.Context(), &Route{
		PluginConfigID: "pc-1", ServiceID: "svc-1", Plugins: map[string]any{"key-auth": map[string]any{}},
	})
	if err != nil || info.ManagedElsewhere || !info.ACLInherited {
		t.Fatalf("own key-auth info = %+v (%v)", info, err)
	}
	if len(*f.calls) < 3 {
		t.Fatalf("expected plugin config and service requests: %+v", *f.calls)
	}
	info, err = f.client.RouteAuthInspect(t.Context(), &Route{
		PluginConfigID: "pc-1", Plugins: map[string]any{"jwt-auth": map[string]any{}},
	})
	if err != nil || !info.ManagedElsewhere || !info.ACLInherited {
		t.Fatalf("inherited info = %+v (%v)", info, err)
	}
}

func TestRouteConsumerRestrictionUpdate(t *testing.T) {
	f := newRouteFixture(t, 0)
	route := &Route{ID: "1", Plugins: map[string]any{
		"key-auth":             map[string]any{"key": "old"},
		"consumer-restriction": map[string]any{"whitelist": []any{"old"}},
	}}
	if err := f.client.RouteConsumerRestrictionUpdate(t.Context(), route, &RouteAuthInfo{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	last := (*f.calls)[len(*f.calls)-1]
	if last.method != http.MethodPatch || !strings.Contains(last.body, `"key-auth":null`) || !strings.Contains(last.body, `"consumer-restriction":null`) {
		t.Fatalf("delete patch = %+v", last)
	}
	before := len(*f.calls)
	if err := f.client.RouteConsumerRestrictionUpdate(t.Context(), &Route{ID: "1"}, &RouteAuthInfo{}, nil, nil); err != nil || len(*f.calls) != before {
		t.Fatalf("no-op patch made a request: %v", err)
	}
	if err := f.client.RouteConsumerRestrictionUpdate(t.Context(), route, &RouteAuthInfo{}, []string{"alice"}, map[string]any{"key": "new"}); err != nil {
		t.Fatal(err)
	}
	last = (*f.calls)[len(*f.calls)-1]
	if !strings.Contains(last.body, `"key-auth"`) || !strings.Contains(last.body, `"whitelist":["alice"]`) || !strings.Contains(last.body, `"key":"new"`) {
		t.Fatalf("update patch = %+v", last)
	}
	if err := f.client.RouteConsumerRestrictionUpdate(t.Context(), route, &RouteAuthInfo{ManagedElsewhere: true}, []string{"bob"}, map[string]any{"key": "ignored"}); err != nil {
		t.Fatal(err)
	}
	last = (*f.calls)[len(*f.calls)-1]
	if strings.Contains(last.body, "key-auth") {
		t.Fatalf("managed-elsewhere patch wrote key-auth: %+v", last)
	}
}

func TestApisixRequestErrors(t *testing.T) {
	f := newRouteFixture(t, http.StatusBadRequest)
	if _, err := f.client.RouteList(t.Context()); err == nil {
		t.Fatal("bad status accepted")
	}
	var apiErr *APIError
	if _, err := f.client.RouteInspect(t.Context(), "1"); !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest || apiErr.Body == "" {
		t.Fatalf("APIError = %+v (%v)", apiErr, err)
	}
	if got := (&APIError{StatusCode: 500}).Error(); got != "Apisix 返回错误状态码 500" {
		t.Fatalf("APIError message = %q", got)
	}
	f.client.httpClient.Transport = apisixErrorTransport{}
	if err := f.client.RouteStatusPatch(t.Context(), "1", 1); err == nil {
		t.Fatal("transport error swallowed")
	}
	if _, err := f.client.doRequest(t.Context(), http.MethodPost, "/routes", make(chan int)); err == nil || !strings.Contains(err.Error(), "序列化请求体失败") {
		t.Fatalf("unmarshalable body = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.client.doRequest(ctx, http.MethodGet, "/routes", nil); err == nil {
		t.Fatal("canceled request accepted")
	}
}

type apisixErrorTransport struct{}

func (apisixErrorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("transport unavailable")
}
