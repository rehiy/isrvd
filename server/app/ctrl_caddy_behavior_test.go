package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	pkgCaddy "isrvd/pkgs/caddy"
	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/caddy"
)

// caddyHandlerFake 是有状态的伪 Caddy Admin API，供控制器 handler 走通完整业务链路。
type caddyHandlerFake struct {
	mu      sync.Mutex
	cfg     map[string]any
	etag    int
	failure bool
}

func (f *caddyHandlerFake) setFailure(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failure = on
}

func newCaddyHandlerApp(t *testing.T) (*App, *caddy.Service, *caddyHandlerFake) {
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
	f := &caddyHandlerFake{cfg: initial}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.failure {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"message":"injected failure"}`)
			return
		}
		switch {
		case r.URL.Path == "/metrics":
			_, _ = io.WriteString(w, "caddy_http_requests_total 3\n")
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
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)
	svc, err := caddy.NewServiceWithConfig(t.Context(), &config.CaddyConfig{AdminURL: upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	previous := config.Current()
	snapshot := *previous
	snapshot.Members = map[string]*config.MemberConfig{
		"member": {Username: "member", Founder: true},
	}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })
	app := &App{serviceGeneration: &serviceGeneration{accountSvc: &account.Service{}}}
	app.availability.Store(&availableServices{caddySvc: svc})
	return app, svc, f
}

func caddyJSONContext(t *testing.T, method, target string, body any) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		var data []byte
		switch value := body.(type) {
		case string:
			data = []byte(value)
		default:
			var err error
			data, err = json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
		}
		reader = strings.NewReader(string(data))
	}
	c, w := filerContext(method, target, reader)
	if reader != nil {
		c.Request.Header.Set("Content-Type", "application/json")
	}
	return c, w
}

type caddyHandlerCase struct {
	name     string
	method   string
	target   string
	body     any
	params   gin.Params
	handler  func(*App) gin.HandlerFunc
	setup    func(*testing.T, *caddy.Service)
	bodyFn   func(*caddy.Service) any
	targetFn func(string) string
	status   int
	message  string
}

func runCaddyHandlerCase(t *testing.T, tt caddyHandlerCase) {
	t.Helper()
	app, svc, _ := newCaddyHandlerApp(t)
	if tt.setup != nil {
		tt.setup(t, svc)
	}
	body := tt.body
	if tt.bodyFn != nil {
		body = tt.bodyFn(svc)
	}
	c, w := caddyJSONContext(t, tt.method, tt.target, body)
	c.Params = tt.params
	tt.handler(app)(c)
	filerStatus(t, w, tt.status, tt.message)
}

func TestCaddyRoutesDefinition(t *testing.T) {
	routes := (&App{}).defineCaddyRoutes()
	if len(routes) != 25 {
		t.Fatalf("routes = %d, want 25", len(routes))
	}
	seen := map[string]bool{}
	for _, route := range routes {
		key := route.Method + " " + route.Path
		if seen[key] {
			t.Fatalf("duplicate route %s", key)
		}
		seen[key] = true
		if route.Module != "caddy" || route.Label == "" || route.Handler == nil {
			t.Fatalf("incomplete route %+v", route)
		}
	}
}

func TestRespondCaddyErrorMapping(t *testing.T) {
	for _, tt := range []struct {
		name     string
		err      error
		fallback []int
		status   int
		code     string
	}{
		{name: "default", err: errors.New("boom"), status: http.StatusInternalServerError},
		{name: "fallback", err: errors.New("boom"), fallback: []int{http.StatusBadRequest}, status: http.StatusBadRequest},
		{name: "revision required", err: caddy.ErrRouteRevisionRequired, status: http.StatusPreconditionRequired},
		{name: "revision changed", err: caddy.ErrRouteRevisionChanged, status: http.StatusConflict, code: "revision_conflict"},
		{name: "config changed", err: pkgCaddy.ErrConfigChanged, status: http.StatusConflict, code: "revision_conflict"},
		{name: "invalid position", err: caddy.ErrInvalidRoutePosition, status: http.StatusBadRequest},
		{name: "deadline", err: context.DeadlineExceeded, status: http.StatusGatewayTimeout},
		{name: "name invalid", err: caddy.ErrServerNameInvalid, status: http.StatusBadRequest},
		{name: "config invalid", err: caddy.ErrServerConfigInvalid, status: http.StatusBadRequest},
		{name: "server not found", err: caddy.ErrServerNotFound, status: http.StatusNotFound, code: "target_not_found"},
		{name: "route not found", err: caddy.ErrRouteNotFound, status: http.StatusNotFound, code: "target_not_found"},
		{name: "upstream not found", err: &pkgCaddy.HTTPError{StatusCode: http.StatusNotFound}, status: http.StatusNotFound},
		{name: "upstream conflict", err: &pkgCaddy.HTTPError{StatusCode: http.StatusConflict}, status: http.StatusConflict},
		{name: "server exists", err: caddy.ErrServerExists, status: http.StatusConflict},
		{name: "default server", err: caddy.ErrDefaultServer, status: http.StatusConflict},
		{name: "last server", err: caddy.ErrLastServer, status: http.StatusConflict},
		{name: "upstream 422", err: &pkgCaddy.HTTPError{Method: "GET", Path: "/config/", StatusCode: 422, Body: "bad"}, status: 422},
		{name: "upstream 400 with fallback", err: &pkgCaddy.HTTPError{StatusCode: 400}, fallback: []int{400}, status: 400},
		{name: "upstream 503", err: &pkgCaddy.HTTPError{StatusCode: 503}, status: http.StatusBadGateway},
		{name: "transport", err: &url.Error{Op: "Get", Err: errors.New("dial failed")}, status: http.StatusBadGateway},
		{name: "sentinel overrides fallback", err: caddy.ErrRouteNotFound, fallback: []int{400}, status: http.StatusNotFound, code: "target_not_found"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, w := filerContext(http.MethodGet, "/", nil)
			respondCaddyError(c, tt.err, tt.fallback...)
			filerStatus(t, w, tt.status, "")
			var body struct {
				Message string            `json:"message"`
				Payload map[string]string `json:"payload"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Message != tt.err.Error() || body.Payload["code"] != tt.code {
				t.Fatalf("body = %s, want message %q and code %q", w.Body.String(), tt.err.Error(), tt.code)
			}
		})
	}
}

func TestCaddyHandlerSuccessPaths(t *testing.T) {
	for _, tt := range []caddyHandlerCase{
		{name: "metrics on", method: http.MethodPut, target: "/api/caddy/metrics", body: `{"enabled":true}`, handler: func(a *App) gin.HandlerFunc { return a.caddyMetricsUpdate }, status: http.StatusOK, message: "指标已开启"},
		{name: "metrics off", method: http.MethodPut, target: "/api/caddy/metrics", body: `{"enabled":false}`, handler: func(a *App) gin.HandlerFunc { return a.caddyMetricsUpdate }, status: http.StatusOK, message: "指标已关闭"},
		{name: "metrics bind", method: http.MethodPut, target: "/api/caddy/metrics", body: `{}`, handler: func(a *App) gin.HandlerFunc { return a.caddyMetricsUpdate }, status: http.StatusBadRequest},

		{name: "server list", method: http.MethodGet, target: "/api/caddy/servers", handler: func(a *App) gin.HandlerFunc { return a.caddyServerList }, status: http.StatusOK, message: "srv0"},
		{name: "server inspect", method: http.MethodGet, target: "/api/caddy/server/srv0", params: gin.Params{{Key: "name", Value: "srv0"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyServerInspect }, status: http.StatusOK, message: "srv0"},
		{name: "server inspect bind", method: http.MethodGet, target: "/api/caddy/server/srv0", handler: func(a *App) gin.HandlerFunc { return a.caddyServerInspect }, status: http.StatusBadRequest},
		{name: "server inspect missing", method: http.MethodGet, target: "/api/caddy/server/missing", params: gin.Params{{Key: "name", Value: "missing"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyServerInspect }, status: http.StatusNotFound},
		{name: "server create", method: http.MethodPost, target: "/api/caddy/server", body: map[string]any{"name": "api", "listen": []string{":8080"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyServerCreate }, status: http.StatusOK, message: "Caddy 服务创建成功"},
		{name: "server create bind", method: http.MethodPost, target: "/api/caddy/server", body: `{}`, handler: func(a *App) gin.HandlerFunc { return a.caddyServerCreate }, status: http.StatusBadRequest},
		{name: "server create duplicate", method: http.MethodPost, target: "/api/caddy/server", body: map[string]any{"name": "srv0", "listen": []string{":8080"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyServerCreate }, status: http.StatusConflict},
		{name: "server update", method: http.MethodPut, target: "/api/caddy/server/srv0", params: gin.Params{{Key: "name", Value: "srv0"}}, body: map[string]any{"listen": []string{":9090"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyServerUpdate }, status: http.StatusOK, message: "Caddy 服务更新成功"},
		{name: "server update uri bind", method: http.MethodPut, target: "/api/caddy/server/srv0", body: map[string]any{"listen": []string{":9090"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyServerUpdate }, status: http.StatusBadRequest},
		{name: "server update body bind", method: http.MethodPut, target: "/api/caddy/server/srv0", params: gin.Params{{Key: "name", Value: "srv0"}}, body: `{}`, handler: func(a *App) gin.HandlerFunc { return a.caddyServerUpdate }, status: http.StatusBadRequest},
		{name: "server delete", method: http.MethodDelete, target: "/api/caddy/server/api", params: gin.Params{{Key: "name", Value: "api"}}, setup: func(t *testing.T, s *caddy.Service) {
			if err := s.ServerCreate(t.Context(), caddy.ServerCreateRequest{Name: "api", ServerForm: caddy.ServerForm{Listen: []string{":8080"}}}); err != nil {
				t.Fatal(err)
			}
		}, handler: func(a *App) gin.HandlerFunc { return a.caddyServerDelete }, status: http.StatusOK, message: "Caddy 服务删除成功"},
		{name: "server delete bind", method: http.MethodDelete, target: "/api/caddy/server/srv0", handler: func(a *App) gin.HandlerFunc { return a.caddyServerDelete }, status: http.StatusBadRequest},
		{name: "server delete default", method: http.MethodDelete, target: "/api/caddy/server/srv0", params: gin.Params{{Key: "name", Value: "srv0"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyServerDelete }, status: http.StatusConflict},

		{name: "info", method: http.MethodGet, target: "/api/caddy/info", handler: func(a *App) gin.HandlerFunc { return a.caddyInfoInspect }, status: http.StatusOK, message: "available"},
		{name: "config inspect", method: http.MethodGet, target: "/api/caddy/config", handler: func(a *App) gin.HandlerFunc { return a.caddyConfigInspect }, status: http.StatusOK, message: "srv0"},
		{name: "config load", method: http.MethodPost, target: "/api/caddy/config", body: `{"config":{"apps":{}}}`, handler: func(a *App) gin.HandlerFunc { return a.caddyConfigLoad }, status: http.StatusOK, message: "Caddy 配置已加载"},
		{name: "config load bind", method: http.MethodPost, target: "/api/caddy/config", body: `{}`, handler: func(a *App) gin.HandlerFunc { return a.caddyConfigLoad }, status: http.StatusBadRequest},
		{name: "config load invalid", method: http.MethodPost, target: "/api/caddy/config", body: `{"config":[1,2]}`, handler: func(a *App) gin.HandlerFunc { return a.caddyConfigLoad }, status: http.StatusBadRequest},
		{name: "global inspect", method: http.MethodGet, target: "/api/caddy/global", handler: func(a *App) gin.HandlerFunc { return a.caddyGlobalInspect }, status: http.StatusOK, message: "logLevel"},
		{name: "global update", method: http.MethodPut, target: "/api/caddy/global", body: `{"logLevel":"DEBUG"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyGlobalUpdate }, status: http.StatusOK, message: "全局选项已更新"},
		{name: "global update bind", method: http.MethodPut, target: "/api/caddy/global", body: `{"localCerts":"no"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyGlobalUpdate }, status: http.StatusBadRequest},

		{name: "route list", method: http.MethodGet, target: "/api/caddy/routes", handler: func(a *App) gin.HandlerFunc { return a.caddyRouteList }, status: http.StatusOK, message: "g0"},
		{name: "route snapshot", method: http.MethodGet, target: "/api/caddy/routes?snapshot=true", handler: func(a *App) gin.HandlerFunc { return a.caddyRouteList }, status: http.StatusOK, message: "revision"},
		{name: "route list bind", method: http.MethodGet, target: "/api/caddy/routes?snapshot=bad", handler: func(a *App) gin.HandlerFunc { return a.caddyRouteList }, status: http.StatusBadRequest},
		{name: "route list missing server", method: http.MethodGet, target: "/api/caddy/routes?server=missing", handler: func(a *App) gin.HandlerFunc { return a.caddyRouteList }, status: http.StatusNotFound},
		{name: "route inspect", method: http.MethodGet, target: "/api/caddy/route/0", params: gin.Params{{Key: "index", Value: "0"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteInspect }, status: http.StatusOK, message: "g0"},
		{name: "route inspect index", method: http.MethodGet, target: "/api/caddy/route/abc", params: gin.Params{{Key: "index", Value: "abc"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteInspect }, status: http.StatusBadRequest, message: "index 必须为整数"},
		{name: "route inspect missing", method: http.MethodGet, target: "/api/caddy/route/99", params: gin.Params{{Key: "index", Value: "99"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteInspect }, status: http.StatusNotFound},
		{name: "route create", method: http.MethodPost, target: "/api/caddy/route", body: `{"group":"g-new"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteCreate }, status: http.StatusOK, message: "Caddy 路由创建成功"},
		{name: "route create query bind", method: http.MethodPost, target: "/api/caddy/route?index=abc", body: `{"group":"g-new"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteCreate }, status: http.StatusBadRequest},
		{name: "route create body bind", method: http.MethodPost, target: "/api/caddy/route", body: `[1,2]`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteCreate }, status: http.StatusBadRequest},
		{name: "route create bad position", method: http.MethodPost, target: "/api/caddy/route?index=99", body: `{"group":"g-new"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteCreate }, status: http.StatusPreconditionRequired},
		{name: "route update", method: http.MethodPut, target: "/api/caddy/route/0", params: gin.Params{{Key: "index", Value: "0"}}, body: `{"group":"g-updated"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteUpdate }, status: http.StatusOK, message: "Caddy 路由更新成功"},
		{name: "route update index", method: http.MethodPut, target: "/api/caddy/route/abc", params: gin.Params{{Key: "index", Value: "abc"}}, body: `{"group":"g"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteUpdate }, status: http.StatusBadRequest},
		{name: "route update body bind", method: http.MethodPut, target: "/api/caddy/route/0", params: gin.Params{{Key: "index", Value: "0"}}, body: `[1]`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteUpdate }, status: http.StatusBadRequest},
		{name: "route update stale revision", method: http.MethodPut, target: "/api/caddy/route/0?revision=stale", params: gin.Params{{Key: "index", Value: "0"}}, body: `{"group":"g"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteUpdate }, status: http.StatusConflict},
		{name: "route delete", method: http.MethodDelete, target: "/api/caddy/route/1", params: gin.Params{{Key: "index", Value: "1"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteDelete }, status: http.StatusOK, message: "Caddy 路由删除成功"},
		{name: "route delete index", method: http.MethodDelete, target: "/api/caddy/route/abc", params: gin.Params{{Key: "index", Value: "abc"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteDelete }, status: http.StatusBadRequest},
		{name: "route delete missing", method: http.MethodDelete, target: "/api/caddy/route/99", params: gin.Params{{Key: "index", Value: "99"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteDelete }, status: http.StatusNotFound},
		{name: "route move index", method: http.MethodPut, target: "/api/caddy/route/0/position", params: gin.Params{{Key: "index", Value: "abc"}}, body: `{"index":1}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteMove }, status: http.StatusBadRequest},
		{name: "route move body bind", method: http.MethodPut, target: "/api/caddy/route/0/position", params: gin.Params{{Key: "index", Value: "0"}}, body: `{}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteMove }, status: http.StatusBadRequest},
		{name: "route move no revision", method: http.MethodPut, target: "/api/caddy/route/0/position", params: gin.Params{{Key: "index", Value: "0"}}, body: `{"index":1}`, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteMove }, status: http.StatusPreconditionRequired},
		{name: "route move success", method: http.MethodPut, target: "/api/caddy/route/0/position", params: gin.Params{{Key: "index", Value: "0"}}, bodyFn: func(s *caddy.Service) any {
			_, revision, _ := s.RouteList(context.Background(), "")
			return map[string]any{"index": 1, "revision": revision}
		}, handler: func(a *App) gin.HandlerFunc { return a.caddyRouteMove }, status: http.StatusOK, message: "Caddy 路由顺序已更新"},

		{name: "basic auth list", method: http.MethodGet, target: "/api/caddy/basic-auth", handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthList }, status: http.StatusOK},
		{name: "basic auth snapshot", method: http.MethodGet, target: "/api/caddy/basic-auth?snapshot=true", handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthList }, status: http.StatusOK, message: "revision"},
		{name: "basic auth list bind", method: http.MethodGet, target: "/api/caddy/basic-auth?snapshot=bad", handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthList }, status: http.StatusBadRequest},
		{name: "basic auth list missing server", method: http.MethodGet, target: "/api/caddy/basic-auth?server=missing", handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthList }, status: http.StatusNotFound},
		{name: "cert list", method: http.MethodGet, target: "/api/caddy/certs", handler: func(a *App) gin.HandlerFunc { return a.caddyCertList }, status: http.StatusOK, message: `"message":"扫描证书缓存失败","payload":[]`},
		{name: "cert create", method: http.MethodPost, target: "/api/caddy/cert", body: `{"source":"automate","subject":"app.example.invalid"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyCertCreate }, status: http.StatusOK, message: "Caddy SSL 证书创建成功"},
		{name: "cert create bind", method: http.MethodPost, target: "/api/caddy/cert", body: `[1]`, handler: func(a *App) gin.HandlerFunc { return a.caddyCertCreate }, status: http.StatusBadRequest},
		{name: "cert create invalid", method: http.MethodPost, target: "/api/caddy/cert", body: `{"source":"unknown"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyCertCreate }, status: http.StatusBadRequest},
		{name: "cert update bind", method: http.MethodPut, target: "/api/caddy/cert/key", body: `[1]`, handler: func(a *App) gin.HandlerFunc { return a.caddyCertUpdate }, status: http.StatusBadRequest},
		{name: "cert update missing", method: http.MethodPut, target: "/api/caddy/cert/automate-99", params: gin.Params{{Key: "key", Value: "automate-99"}}, body: `{"source":"automate","subject":"new.example.invalid"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyCertUpdate }, status: http.StatusBadRequest},
		{name: "cert update success", method: http.MethodPut, target: "/api/caddy/cert/automate-0", params: gin.Params{{Key: "key", Value: "automate-0"}}, body: `{"source":"automate","subject":"new.example.invalid"}`, setup: createCaddyCert, handler: func(a *App) gin.HandlerFunc { return a.caddyCertUpdate }, status: http.StatusOK, message: "Caddy SSL 证书更新成功"},
		{name: "cert delete missing", method: http.MethodDelete, target: "/api/caddy/cert/automate-99", params: gin.Params{{Key: "key", Value: "automate-99"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyCertDelete }, status: http.StatusBadRequest},
		{name: "cert delete success", method: http.MethodDelete, target: "/api/caddy/cert/automate-0", params: gin.Params{{Key: "key", Value: "automate-0"}}, setup: createCaddyCert, handler: func(a *App) gin.HandlerFunc { return a.caddyCertDelete }, status: http.StatusOK, message: "Caddy SSL 证书删除成功"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runCaddyHandlerCase(t, tt)
		})
	}
}

func createCaddyCert(t *testing.T, s *caddy.Service) {
	t.Helper()
	if err := s.CertCreate(t.Context(), caddy.CertForm{Source: caddy.CertSourceAutomate, Subject: "app.example.invalid"}); err != nil {
		t.Fatal(err)
	}
}

func addCaddyAuthRoute(t *testing.T, s *caddy.Service) (int, string) {
	t.Helper()
	route := pkgCaddy.Route{Group: "auth", Handle: []pkgCaddy.Handler{pkgCaddy.HandlerBasicAuth("realm", []pkgCaddy.BasicAuthAccount{{Username: "alice", Password: "bcrypt-hash"}})}}
	index, err := s.RouteCreate(t.Context(), "", route, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.BasicAuthSnapshot(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	return index, snapshot.Revision
}

func TestCaddyBasicAuthHandlerFlows(t *testing.T) {
	app, svc, _ := newCaddyHandlerApp(t)
	index, revision := addCaddyAuthRoute(t, svc)
	params := gin.Params{{Key: "index", Value: fmt.Sprint(index)}}

	for _, tt := range []caddyHandlerCase{
		{name: "user create index bind", method: http.MethodPost, target: "/api/caddy/basic-auth/abc/users", params: gin.Params{{Key: "index", Value: "abc"}}, body: `{}`, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserCreate }, status: http.StatusBadRequest},
		{name: "user create body bind", method: http.MethodPost, target: "/api/caddy/basic-auth/0/users", params: params, body: `{}`, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserCreate }, status: http.StatusBadRequest},
		{name: "user create no revision", method: http.MethodPost, target: "/api/caddy/basic-auth/0/users", params: params, body: `{"username":"bob","password":"secret"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserCreate }, status: http.StatusPreconditionRequired},
		{name: "user create success", method: http.MethodPost, target: "/api/caddy/basic-auth/0/users", params: params, bodyFn: func(*caddy.Service) any {
			return map[string]string{"username": "bob", "password": "secret", "realm": "realm", "revision": revision}
		}, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserCreate }, status: http.StatusOK, message: "账号添加成功"},
		{name: "user create bad route", method: http.MethodPost, target: "/api/caddy/basic-auth/99/users", params: gin.Params{{Key: "index", Value: "99"}}, body: `{"username":"bob","password":"secret","revision":"stale"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserCreate }, status: http.StatusConflict},
		{name: "user delete index bind", method: http.MethodDelete, target: "/api/caddy/basic-auth/abc/users/bob", params: gin.Params{{Key: "index", Value: "abc"}}, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserDelete }, status: http.StatusBadRequest},
		{name: "user delete no revision", method: http.MethodDelete, target: "/api/caddy/basic-auth/0/users/bob", params: params, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserDelete }, status: http.StatusPreconditionRequired},
		{name: "user delete unknown user", method: http.MethodDelete, targetFn: func(revision string) string { return "/api/caddy/basic-auth/0/users/ghost?revision=" + revision }, params: append(append(gin.Params{}, params...), gin.Param{Key: "username", Value: "ghost"}), handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserDelete }, status: http.StatusBadRequest},
		{name: "user delete success", method: http.MethodDelete, targetFn: func(revision string) string { return "/api/caddy/basic-auth/0/users/bob?revision=" + revision }, params: append(append(gin.Params{}, params...), gin.Param{Key: "username", Value: "bob"}), handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthUserDelete }, status: http.StatusOK, message: "账号删除成功"},
		{name: "config update index bind", method: http.MethodPut, target: "/api/caddy/basic-auth/abc/config", params: gin.Params{{Key: "index", Value: "abc"}}, body: `{}`, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthConfigUpdate }, status: http.StatusBadRequest},
		{name: "config update body bind", method: http.MethodPut, target: "/api/caddy/basic-auth/0/config", params: params, body: `[1]`, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthConfigUpdate }, status: http.StatusBadRequest},
		{name: "config update no revision", method: http.MethodPut, target: "/api/caddy/basic-auth/0/config", params: params, body: `{"realm":"new"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthConfigUpdate }, status: http.StatusPreconditionRequired},
		{name: "config update stale revision", method: http.MethodPut, target: "/api/caddy/basic-auth/0/config", params: params, body: `{"realm":"new","revision":"stale"}`, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthConfigUpdate }, status: http.StatusConflict},
		{name: "config update success", method: http.MethodPut, target: "/api/caddy/basic-auth/0/config", params: params, bodyFn: func(*caddy.Service) any { return map[string]string{"realm": "new", "revision": revision} }, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthConfigUpdate }, status: http.StatusOK, message: "配置更新成功"},
		{name: "config update forbidden removal", method: http.MethodPut, target: "/api/caddy/basic-auth/0/config", params: params, bodyFn: func(*caddy.Service) any {
			return map[string]any{"revision": revision, "removeUsers": []string{"alice"}}
		}, handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthConfigUpdate }, status: http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			snapshot, err := svc.BasicAuthSnapshot(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			revision = snapshot.Revision
			if tt.name == "config update forbidden removal" {
				cfg := *config.Current()
				cfg.Members = map[string]*config.MemberConfig{"member": {Username: "member"}}
				config.Publish(&cfg)
			}
			target := tt.target
			if tt.targetFn != nil {
				target = tt.targetFn(revision)
			}
			body := tt.body
			if tt.bodyFn != nil {
				body = tt.bodyFn(svc)
			}
			c, w := caddyJSONContext(t, tt.method, target, body)
			c.Params = tt.params
			tt.handler(app)(c)
			filerStatus(t, w, tt.status, tt.message)
		})
	}
}

func TestCaddyHandlerServiceFailures(t *testing.T) {
	for _, tt := range []struct {
		name    string
		handler func(*App) gin.HandlerFunc
		method  string
		target  string
		body    any
		params  gin.Params
		status  int
	}{
		{name: "metrics", handler: func(a *App) gin.HandlerFunc { return a.caddyMetricsUpdate }, method: http.MethodPut, body: `{"enabled":true}`, status: http.StatusBadGateway},
		{name: "server list", handler: func(a *App) gin.HandlerFunc { return a.caddyServerList }, method: http.MethodGet, status: http.StatusBadGateway},
		{name: "server update", handler: func(a *App) gin.HandlerFunc { return a.caddyServerUpdate }, method: http.MethodPut, body: `{"listen":[":9090"]}`, params: gin.Params{{Key: "name", Value: "srv0"}}, status: http.StatusBadGateway},
		{name: "info", handler: func(a *App) gin.HandlerFunc { return a.caddyInfoInspect }, method: http.MethodGet, status: http.StatusOK},
		{name: "config inspect", handler: func(a *App) gin.HandlerFunc { return a.caddyConfigInspect }, method: http.MethodGet, status: http.StatusBadGateway},
		{name: "config load", handler: func(a *App) gin.HandlerFunc { return a.caddyConfigLoad }, method: http.MethodPost, body: `{"config":{"apps":{}}}`, status: http.StatusBadGateway},
		{name: "global", handler: func(a *App) gin.HandlerFunc { return a.caddyGlobalInspect }, method: http.MethodGet, status: http.StatusBadGateway},
		{name: "global update", handler: func(a *App) gin.HandlerFunc { return a.caddyGlobalUpdate }, method: http.MethodPut, body: `{"logLevel":"DEBUG"}`, status: http.StatusBadGateway},
		{name: "route list", handler: func(a *App) gin.HandlerFunc { return a.caddyRouteList }, method: http.MethodGet, status: http.StatusBadGateway},
		{name: "route inspect", handler: func(a *App) gin.HandlerFunc { return a.caddyRouteInspect }, method: http.MethodGet, params: gin.Params{{Key: "index", Value: "0"}}, status: http.StatusBadGateway},
		{name: "cert list", handler: func(a *App) gin.HandlerFunc { return a.caddyCertList }, method: http.MethodGet, status: http.StatusBadGateway},
		{name: "basic auth list", handler: func(a *App) gin.HandlerFunc { return a.caddyBasicAuthList }, method: http.MethodGet, status: http.StatusBadGateway},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app, _, fake := newCaddyHandlerApp(t)
			fake.setFailure(true)
			c, w := caddyJSONContext(t, tt.method, "/api/caddy/handler", tt.body)
			c.Params = tt.params
			tt.handler(app)(c)
			filerStatus(t, w, tt.status, "")
		})
	}
}
