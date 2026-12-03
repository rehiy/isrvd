package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/overview"
)

func TestGatewayBootstrapSkipsLocalBusinessProbes(t *testing.T) {
	previous := config.Current()
	snapshot := *previous
	snapshot.THA = &config.THAConfig{
		Enabled: true, HeaderName: "X-Test-User", TrustedCIDRs: []string{"127.0.0.1"},
	}
	snapshot.Copilot = &config.CopilotConfig{BaseURL: "https://example.test", APIKey: "fixture"}
	snapshot.Members = map[string]*config.MemberConfig{"owner": {Username: "owner", Founder: true}}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	accountService := account.NewService()
	t.Cleanup(accountService.Close)
	app := &App{
		lifecycleCtx: t.Context(),
		serviceGeneration: &serviceGeneration{
			accountSvc: accountService, overviewSvc: overview.NewService(),
		},
	}
	var calls int
	app.availability.Store(&availableServices{probes: map[string]func(context.Context) bool{
		"node": nil,
		"apisix": func(context.Context) bool {
			calls++
			return true
		},
	}})
	app.resetRequestContext()
	t.Cleanup(app.requestsCancel)
	originalApp := running.Swap(app)
	t.Cleanup(func() { running.Store(originalApp) })

	for _, username := range []string{"", "owner"} {
		req := httptest.NewRequest(http.MethodGet, "/api/overview/bootstrap", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Test-User", username)
		account.TrustGatewayIdentity(req)

		status, body, err := GatewayBootstrap(req)
		if err != nil || status != http.StatusOK {
			t.Fatalf("bootstrap returned %d, error %v", status, err)
		}
		var response struct {
			Success bool              `json:"success"`
			Payload BootstrapResponse `json:"payload"`
		}
		if err := json.Unmarshal(body, &response); err != nil {
			t.Fatal(err)
		}
		data := response.Payload
		if !response.Success || data.Auth == nil || data.Auth.Username != username {
			t.Fatalf("unexpected bootstrap identity: %+v", data.Auth)
		}
		if username == "" {
			if data.Config != nil || data.Probe != nil {
				t.Fatal("anonymous bootstrap exposed authenticated data")
			}
		} else if data.Config == nil || data.Probe == nil || !data.Probe.Node || !data.Probe.Copilot || data.Probe.Apisix {
			t.Fatalf("unexpected node-view bootstrap: %+v", data)
		}
	}
	if calls != 0 {
		t.Fatalf("node-view bootstrap ran %d center business probes", calls)
	}
	local := &BootstrapResponse{}
	app.fillBootstrap(t.Context(), "owner", true, local)
	if calls != 1 || !local.Probe.Apisix {
		t.Fatal("local bootstrap did not run its business probe")
	}
}

func TestGatewayAuthorizeUsesMatchedRouteForQueryToken(t *testing.T) {
	previous := config.Current()
	snapshot := *previous
	snapshot.THA = &config.THAConfig{}
	snapshot.Members = map[string]*config.MemberConfig{"owner": {Username: "owner", Founder: true}}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	token, err := account.ServiceToken()
	if err != nil {
		t.Fatal(err)
	}
	accountService := account.NewService()
	t.Cleanup(accountService.Close)
	app := &App{
		lifecycleCtx: t.Context(),
		routeIndex:   make(map[string]Route),
		serviceGeneration: &serviceGeneration{
			accountSvc: accountService,
		},
	}
	for _, route := range app.collectRoutes() {
		app.routeIndex[route.Method+" "+APINamespace+route.Path] = route
	}
	app.initGatewayPermissions()
	app.resetRequestContext()
	t.Cleanup(app.requestsCancel)
	originalApp := running.Swap(app)
	t.Cleanup(func() { running.Store(originalApp) })

	for _, tt := range []struct {
		name, method, path string
		header, websocket  bool
		status             int
		audit              bool
	}{
		{name: "download", method: "GET", path: "/api/filer/download", status: http.StatusOK},
		{name: "parameterized log stream", method: "GET", path: "/api/docker/container/test/logs/stream", status: http.StatusOK},
		{name: "ordinary GET", method: "GET", path: "/api/monitor/host", status: http.StatusUnauthorized},
		{name: "websocket", method: "GET", path: "/api/shell", websocket: true, status: http.StatusOK, audit: true},
		{name: "shell without upgrade", method: "GET", path: "/api/shell", status: http.StatusUnauthorized},
		{name: "post upgrade", method: "POST", path: "/api/filer/download", websocket: true, status: http.StatusUnauthorized},
		{name: "head query token", method: "HEAD", path: "/api/filer/download", status: http.StatusUnauthorized},
		{name: "head with valid header", method: "HEAD", path: "/api/filer/download", header: true, status: http.StatusForbidden},
		{name: "unclean path with valid header", method: "GET", path: "/api/filer/../filer/download", header: true, status: http.StatusForbidden},
		{name: "ordinary GET with valid header", method: "GET", path: "/api/monitor/host", header: true, status: http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path+"?token="+token, nil)
			if tt.header {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			if tt.websocket {
				req.Header.Set("Connection", "Upgrade")
				req.Header.Set("Upgrade", "websocket")
			}
			user, audit, status, err := GatewayAuthorize(req)
			if status != tt.status || audit != tt.audit || (status == http.StatusOK) != (user == "owner" && err == nil) {
				t.Fatalf("authorization returned %d, user %q, audit %v, error %v", status, user, audit, err)
			}
		})
	}
}

func TestOptionalJSONRequestBinding(t *testing.T) {
	previous := config.Current()
	snapshot := *previous
	snapshot.Passkey = &config.PasskeyConfig{}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	accountSvc := account.NewService()
	t.Cleanup(accountSvc.Close)
	app := &App{serviceGeneration: &serviceGeneration{accountSvc: accountSvc}}
	router := gin.New()
	router.POST("/login", app.accountPasskeyLoginBegin)
	router.POST("/register", app.accountPasskeyRegisterBegin)
	router.POST("/process/:pid", app.localProcessKill)

	for _, tt := range []struct {
		path, body, message string
		status              int
	}{
		{"/login", "", "Passkey 未启用", http.StatusBadRequest},
		{"/login", `{"username":false}`, "cannot unmarshal", http.StatusBadRequest},
		{"/register", "", "Passkey 未启用", http.StatusBadRequest},
		{"/register", `{"displayName":false}`, "cannot unmarshal", http.StatusBadRequest},
		{"/process/1", "", "不允许终止", http.StatusForbidden},
		{"/process/1", `{"force":"invalid"}`, "cannot unmarshal", http.StatusBadRequest},
	} {
		t.Run(tt.path+"/"+tt.body, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			router.ServeHTTP(w, req)
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.message) {
				t.Fatalf("response = %d %s", w.Code, w.Body)
			}
		})
	}
}
