package caddy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"isrvd/pkgs/caddy"
	"isrvd/server/config"
)

type caddyAdminFake struct {
	mu      sync.Mutex
	cfg     map[string]any
	etag    int
	loads   int
	metrics string
}

func newCaddyAdminFake(t *testing.T) (*Service, *caddyAdminFake) {
	t.Helper()
	initial := map[string]any{
		"logging": map[string]any{"logs": map[string]any{"default": map[string]any{"level": "INFO", "encoder": map[string]any{"format": "console"}}}},
		"apps": map[string]any{
			"http": map[string]any{"servers": map[string]any{
				"srv0": map[string]any{
					"listen": []any{":80"},
					"routes": []any{
						map[string]any{"group": "g0", "handle": []any{map[string]any{"handler": "static_response", "body": "first"}}},
						map[string]any{"group": "g1", "handle": []any{map[string]any{"handler": "static_response", "body": "second"}}},
					},
				},
			}},
			"tls": map[string]any{"automation": map[string]any{"policies": []any{map[string]any{"issuers": []any{map[string]any{"module": "acme", "email": "ops@example.invalid"}}}}}},
		},
	}
	f := &caddyAdminFake{cfg: initial, metrics: "caddy_http_requests_total 3\n"}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/metrics":
			_, _ = io.WriteString(w, f.metrics)
		case r.URL.Path == "/config/" && r.Method == http.MethodGet:
			w.Header().Set("ETag", fmt.Sprintf("v%d", f.etag))
			_ = json.NewEncoder(w).Encode(f.cfg)
		case (r.URL.Path == "/config/" || r.URL.Path == "/load") && r.Method == http.MethodPost:
			if r.URL.Path == "/config/" && r.Header.Get("If-Match") != fmt.Sprintf("v%d", f.etag) {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			var next map[string]any
			if err := json.Unmarshal(body, &next); err != nil || next == nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.cfg, f.etag = next, f.etag+1
			f.loads++
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)
	s, err := NewServiceWithConfig(t.Context(), &config.CaddyConfig{AdminURL: upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	return s, f
}

func TestCaddyServiceLifecycleAndConfig(t *testing.T) {
	if _, err := NewServiceWithConfig(t.Context(), &config.CaddyConfig{}); err == nil || !strings.Contains(err.Error(), "Caddy 未配置") {
		t.Fatalf("missing admin URL = %v", err)
	}
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	if _, err := NewServiceWithConfig(t.Context(), &config.CaddyConfig{AdminURL: closed.URL}); err == nil || !strings.Contains(err.Error(), "Caddy 不可达") {
		t.Fatalf("unreachable admin = %v", err)
	}
	s, fake := newCaddyAdminFake(t)
	if !s.CheckAvailability(t.Context()) || (&Service{}).CheckAvailability(t.Context()) {
		t.Fatal("availability mismatch")
	}
	info, err := s.Info(t.Context())
	if err != nil || !info.Available || info.Servers != 1 || info.Routes != 2 || !info.HasTLS {
		t.Fatalf("info = %+v (%v)", info, err)
	}
	raw, err := s.ConfigAll(t.Context())
	if err != nil || !strings.Contains(string(raw), "srv0") {
		t.Fatalf("ConfigAll = %s (%v)", raw, err)
	}
	if err := s.ConfigLoad(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "配置内容不能为空") {
		t.Fatalf("empty load = %v", err)
	}
	if err := s.ConfigLoad(t.Context(), json.RawMessage(`[1,2]`)); err == nil || !strings.Contains(err.Error(), "JSON 对象") {
		t.Fatalf("array load = %v", err)
	}
	before := fake.loads
	if err := s.ConfigLoad(t.Context(), json.RawMessage(`{"apps":{}}`)); err != nil || fake.loads != before+1 {
		t.Fatalf("valid load = %v, loads = %d", err, fake.loads)
	}
	if info, err := s.Info(t.Context()); err != nil || info.Servers != 0 || !info.Available {
		t.Fatalf("info after load = %+v (%v)", info, err)
	}
}

func TestCaddyServiceGlobalAndMetrics(t *testing.T) {
	s, _ := newCaddyAdminFake(t)
	global, err := s.Global(t.Context())
	if err != nil || global.LogLevel != "INFO" || global.LogFormat != "console" || global.Email != "ops@example.invalid" {
		t.Fatalf("global = %+v (%v)", global, err)
	}
	if err := s.GlobalUpdate(t.Context(), GlobalForm{LogLevel: "DEBUG", LogFormat: "json", Email: "new@example.invalid", GracePeriod: "10s", OnDemandTLS: true, OnDemandAsk: "https://ask.example.invalid"}); err != nil {
		t.Fatal(err)
	}
	global, err = s.Global(t.Context())
	if err != nil || global.LogLevel != "DEBUG" || global.LogFormat != "json" || global.Email != "new@example.invalid" || global.GracePeriod != "10s" || !global.OnDemandTLS || global.OnDemandAsk != "https://ask.example.invalid" {
		t.Fatalf("global after update = %+v (%v)", global, err)
	}
	if enabled, err := s.MetricsStatus(t.Context()); err != nil || enabled {
		t.Fatalf("metrics default = %v (%v)", enabled, err)
	}
	if err := s.MetricsUpdate(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if enabled, err := s.MetricsStatus(t.Context()); err != nil || !enabled {
		t.Fatalf("metrics enabled = %v (%v)", enabled, err)
	}
	if err := s.MetricsUpdate(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if enabled, err := s.MetricsStatus(t.Context()); err != nil || enabled {
		t.Fatalf("metrics disabled = %v (%v)", enabled, err)
	}
	if got := MetricsURL(&config.CaddyConfig{AdminURL: "http://caddy:2019/"}); got != "http://caddy:2019/metrics" {
		t.Fatalf("MetricsURL = %q", got)
	}
	if got := MetricsURL(nil); got != "" {
		t.Fatalf("nil MetricsURL = %q", got)
	}
}

func TestCaddyServiceServerCRUD(t *testing.T) {
	s, _ := newCaddyAdminFake(t)
	list, err := s.ServerList(t.Context())
	if err != nil || len(list) != 1 || list[0].Name != DefaultServerName || list[0].RouteCount != 2 {
		t.Fatalf("ServerList = %+v (%v)", list, err)
	}
	view, err := s.ServerInspect(t.Context(), encodeServerID(DefaultServerName))
	if err != nil || view.Name != DefaultServerName || view.RouteCount != 2 {
		t.Fatalf("ServerInspect = %+v (%v)", view, err)
	}
	if _, err := s.ServerInspect(t.Context(), encodeServerID("missing")); !errors.Is(err, ErrServerNotFound) {
		t.Fatalf("missing server = %v", err)
	}
	if err := s.ServerCreate(t.Context(), ServerCreateRequest{Name: "api", ServerForm: ServerForm{Listen: []string{":8080"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.ServerCreate(t.Context(), ServerCreateRequest{Name: "api", ServerForm: ServerForm{Listen: []string{":8080"}}}); !errors.Is(err, ErrServerExists) {
		t.Fatalf("duplicate server = %v", err)
	}
	if err := s.ServerCreate(t.Context(), ServerCreateRequest{Name: string([]byte{0xff}), ServerForm: ServerForm{Listen: []string{":80"}}}); !errors.Is(err, ErrServerNameInvalid) {
		t.Fatalf("invalid name = %v", err)
	}
	if list, err := s.ServerList(t.Context()); err != nil || len(list) != 2 || list[0].Name != "api" || list[1].Name != DefaultServerName {
		t.Fatalf("list after create = %+v (%v)", list, err)
	}
	if err := s.ServerUpdate(t.Context(), encodeServerID("api"), ServerForm{
		Listen: []string{":9090"}, Protocols: []string{"h1", "h2"}, MaxHeaderBytes: 8192,
		TrustedProxies: &ServerTrustedProxiesForm{Source: "static", Ranges: []string{"127.0.0.1/32"}}, TrustedProxiesStrict: 1,
	}); err != nil {
		t.Fatal(err)
	}
	view, err = s.ServerInspect(t.Context(), encodeServerID("api"))
	if err != nil || view.Listen[0] != ":9090" || view.MaxHeaderBytes != 8192 || view.TrustedProxiesStrict != 1 {
		t.Fatalf("updated view = %+v (%v)", view, err)
	}
	if err := s.ServerDelete(t.Context(), encodeServerID(DefaultServerName)); !errors.Is(err, ErrDefaultServer) {
		t.Fatalf("default server delete = %v", err)
	}
	if err := s.ServerDelete(t.Context(), encodeServerID("api")); err != nil {
		t.Fatal(err)
	}
	if err := s.ServerDelete(t.Context(), encodeServerID("missing")); !errors.Is(err, ErrServerNotFound) {
		t.Fatalf("missing delete = %v", err)
	}
	if err := s.ServerDelete(t.Context(), "!!!"); err == nil {
		t.Fatal("invalid server ID accepted")
	}
}

func TestCaddyServiceRouteCRUD(t *testing.T) {
	s, _ := newCaddyAdminFake(t)
	routes, revision, err := s.RouteList(t.Context(), "")
	if err != nil || len(routes) != 2 || routes[0].Group != "g0" || revision == "" {
		t.Fatalf("RouteList = %+v / %q (%v)", routes, revision, err)
	}
	if _, err := s.RouteInspect(t.Context(), "", 99); !errors.Is(err, ErrRouteNotFound) {
		t.Fatalf("missing route = %v", err)
	}
	view, err := s.RouteInspect(t.Context(), "", 0)
	if err != nil || view.Index != 0 || view.Group != "g0" {
		t.Fatalf("RouteInspect = %+v (%v)", view, err)
	}
	position := 1
	newRoute := caddy.Route{Group: "g-new"}
	if index, err := s.RouteCreate(t.Context(), "", newRoute, &position, revision); err != nil || index != 1 {
		t.Fatalf("RouteCreate = %d (%v)", index, err)
	}
	if _, err := s.RouteCreate(t.Context(), "", newRoute, &position, "stale"); err == nil {
		t.Fatal("stale revision accepted")
	}
	_, revision, err = s.RouteList(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	tooFar := 99
	if _, err := s.RouteCreate(t.Context(), "", newRoute, &tooFar, revision); !errors.Is(err, ErrInvalidRoutePosition) {
		t.Fatalf("invalid position = %v", err)
	}
	routes, revision, err = s.RouteList(t.Context(), "")
	if err != nil || len(routes) != 3 || routes[1].Group != "g-new" {
		t.Fatalf("routes after create = %+v (%v)", routes, err)
	}
	if err := s.RouteUpdate(t.Context(), "", 1, caddy.Route{Group: "g-updated"}, revision); err != nil {
		t.Fatal(err)
	}
	_, revision, err = s.RouteList(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	to := 2
	if err := s.RouteMove(t.Context(), "", 1, RouteMoveRequest{Index: &to, Revision: revision}); err != nil {
		t.Fatal(err)
	}
	routes, revision, err = s.RouteList(t.Context(), "")
	if err != nil || routes[2].Group != "g-updated" {
		t.Fatalf("routes after move = %+v (%v)", routes, err)
	}
	if err := s.RouteUpdate(t.Context(), "", 1, caddy.Route{}, "stale"); err == nil {
		t.Fatal("stale update revision accepted")
	}
	if err := s.RouteDelete(t.Context(), "", 1, "stale"); err == nil {
		t.Fatal("stale delete revision accepted")
	}
	if err := s.RouteDelete(t.Context(), "", 1, revision); err != nil {
		t.Fatal(err)
	}
	if routes, _, err := s.RouteList(t.Context(), ""); err != nil || len(routes) != 2 {
		t.Fatalf("routes after delete = %+v (%v)", routes, err)
	}
	if _, _, err := s.RouteList(t.Context(), "missing"); !errors.Is(err, ErrServerNotFound) {
		t.Fatalf("unknown server route list = %v", err)
	}
}

func TestCaddyServiceCertsAndBasicAuth(t *testing.T) {
	s, _ := newCaddyAdminFake(t)
	if err := s.CertCreate(t.Context(), CertForm{Source: CertSourceAutomate, Subject: "app.example.invalid"}); err != nil {
		t.Fatal(err)
	}
	certs, _, err := s.CertList(t.Context())
	if err != nil || len(certs) != 1 || certs[0].Source != CertSourceAutomate || certs[0].Subject != "app.example.invalid" {
		t.Fatalf("CertList = %+v (%v)", certs, err)
	}
	if _, available, err := s.CertListForAlerts(t.Context()); err != nil || available {
		t.Fatalf("CertListForAlerts = %v (%v)", available, err)
	}
	if err := s.CertUpdate(t.Context(), certs[0].Key, CertForm{Source: CertSourceAutomate, Subject: "new.example.invalid"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CertDelete(t.Context(), certs[0].Key); err != nil {
		t.Fatal(err)
	}
	if certs, _, err := s.CertList(t.Context()); err != nil || len(certs) != 0 {
		t.Fatalf("certs after delete = %+v (%v)", certs, err)
	}
	if err := s.CertDelete(t.Context(), "automate-99"); err == nil {
		t.Fatal("missing cert delete accepted")
	}

	authRoute := caddy.Route{
		Group:  "with-auth",
		Handle: []caddy.Handler{caddy.HandlerBasicAuth("realm", []caddy.BasicAuthAccount{{Username: "alice", Password: "bcrypt-hash"}})},
	}
	index, err := s.RouteCreate(t.Context(), "", authRoute, nil, "")
	if err != nil || index != 2 {
		t.Fatalf("auth route create = %d (%v)", index, err)
	}
	views, err := s.BasicAuthList(t.Context(), "")
	if err != nil || len(views) != 1 || views[0].Index != index {
		t.Fatalf("BasicAuthList = %+v (%v)", views, err)
	}
	snapshot, err := s.BasicAuthSnapshot(t.Context(), "")
	if err != nil || snapshot.Revision == "" || len(snapshot.Routes) != 1 {
		t.Fatalf("BasicAuthSnapshot = %+v (%v)", snapshot, err)
	}
	if err := s.BasicAuthConfigUpdate(t.Context(), "", index, "new-realm", "X-Forwarded-User", BasicAuthConfigOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.BasicAuthUserCreate(t.Context(), "", index, "bob", "secret", "new-realm", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.BasicAuthUserDelete(t.Context(), "", index, "bob"); err != nil {
		t.Fatal(err)
	}
	if err := s.BasicAuthUserCreate(t.Context(), "", 99, "bob", "secret", "realm", ""); err == nil {
		t.Fatal("invalid route index accepted")
	}
	if err := s.BasicAuthUserDelete(t.Context(), "", 99, "alice"); err == nil {
		t.Fatal("invalid route delete accepted")
	}
	if _, err := s.BasicAuthList(t.Context(), "missing"); !errors.Is(err, ErrServerNotFound) {
		t.Fatalf("unknown server basic auth list = %v", err)
	}
}
