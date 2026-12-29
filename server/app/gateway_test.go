package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
	gorillawebsocket "github.com/gorilla/websocket"
	"github.com/rehiy/libgo/websocket"

	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/overview"
	"isrvd/server/service/shell"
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
		options:      StartOptions{NodeManagement: true},
		serviceGeneration: &serviceGeneration{
			accountSvc: accountService, overviewSvc: overview.NewService(),
		},
	}
	var calls, dockerCalls int
	app.availability.Store(&availableServices{probes: map[string]func(context.Context) bool{
		"compose": nil,
		"docker": func(context.Context) bool {
			dockerCalls++
			return dockerCalls == 1
		},
		"apisix": func(context.Context) bool {
			calls++
			return true
		},
	}})
	app.resetRequestContext()
	t.Cleanup(app.requestsCancel)

	for _, username := range []string{"", "owner"} {
		req := httptest.NewRequest(http.MethodGet, "/api/overview/bootstrap", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Test-User", username)
		account.TrustGatewayIdentity(req)

		status, body, err := app.ExternalBootstrap(req)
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
	if dockerCalls != 1 || !local.Probe.Docker || !local.Probe.Compose {
		t.Fatalf("expected a shared engine probe, got %+v (%d calls)", local.Probe, dockerCalls)
	}
	if calls != 1 || !local.Probe.Apisix || !local.Probe.Node {
		t.Fatal("local bootstrap lost a business probe or the node capability")
	}
	app.options = StartOptions{}
	app.fillBootstrap(t.Context(), "owner", true, local)
	if dockerCalls != 2 || local.Probe.Docker || local.Probe.Compose {
		t.Fatal("Docker and Compose should reflect the latest failed probe")
	}
	if local.Probe.Node {
		t.Fatal("local bootstrap exposes the node capability without center routes")
	}
}

func TestExternalAuthorizeUsesRouteMetadata(t *testing.T) {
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
		serviceGeneration: &serviceGeneration{
			accountSvc: accountService,
		},
	}
	app.routeIndex = make(map[string]Route)
	for _, route := range app.collectRoutes() {
		app.routeIndex[route.Method+" "+APINamespace+route.Path] = route
	}
	app.options.PermissionRoutes = []Route{
		{Key: "GET /api/node/nodes", Method: http.MethodGet, Path: "/node/nodes", Module: "node", Label: "查询节点列表"},
	}
	app.resetRequestContext()
	t.Cleanup(app.requestsCancel)

	for _, tt := range []struct {
		name, method, path, key string
		header, websocket       bool
		status                  int
		audit                   bool
	}{
		{name: "download", method: "GET", path: "/api/filer/download", key: "GET /api/filer/download", status: http.StatusOK},
		{name: "Docker logs query token", method: "GET", path: "/api/docker/container/test/logs", key: "GET /api/docker/container/:id/logs", status: http.StatusOK},
		{name: "Swarm logs query token", method: "GET", path: "/api/swarm/service/test/logs", key: "GET /api/swarm/service/:id/logs", status: http.StatusOK},
		{name: "ordinary GET", method: "GET", path: "/api/monitor/host", key: "GET /api/monitor/host", status: http.StatusUnauthorized},
		{name: "websocket", method: "GET", path: "/api/shell", websocket: true, key: "GET /api/shell", status: http.StatusOK, audit: true},
		{name: "shell without upgrade", method: "GET", path: "/api/shell", key: "GET /api/shell", status: http.StatusUnauthorized},
		{name: "post upgrade", method: "POST", path: "/api/filer/download", websocket: true, status: http.StatusUnauthorized},
		{name: "method mismatch with query token", method: http.MethodHead, path: "/api/filer/download", key: "GET /api/filer/download", status: http.StatusUnauthorized},
		{name: "unmatched request with valid header", method: http.MethodGet, path: "/api/unknown", header: true, status: http.StatusForbidden},
		{name: "ordinary GET with valid header", method: "GET", path: "/api/monitor/host", header: true, key: "GET /api/monitor/host", status: http.StatusOK},
		{name: "node listing with valid header", method: http.MethodGet, path: "/api/node/nodes", header: true, key: "GET /api/node/nodes", status: http.StatusOK},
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
			user, audit, status, err := app.ExternalAuthorize(req, tt.key)
			if status != tt.status || audit != tt.audit || (status == http.StatusOK) != (user == "owner" && err == nil) {
				t.Fatalf("authorization returned %d, user %q, audit %v, error %v", status, user, audit, err)
			}
		})
	}
}

func TestShellWebSocketKeepsBashStartupUnmodified(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a Bash PTY")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("requires Bash")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	const prompt = "isrvd-test> "
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("PS1='"+prompt+"'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	previous := config.Current()
	snapshot := *previous
	snapshot.Members = map[string]*config.MemberConfig{"owner": {Username: "owner", Founder: true, HomeDirectory: home}}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })
	accountService := account.NewService()
	t.Cleanup(accountService.Close)
	app := &App{
		wsConfig:          &websocket.ServerConfig{},
		serviceGeneration: &serviceGeneration{accountSvc: accountService, shellSvc: shell.NewService()},
	}
	router := gin.New()
	router.GET("/api/shell", func(c *gin.Context) {
		c.Set("username", "owner")
		app.shellWebSocket(c)
	})
	server := httptest.NewServer(router)
	defer server.Close()
	ws, _, err := gorillawebsocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/shell?shell=bash", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	readPrompt := func() string {
		t.Helper()
		var output strings.Builder
		for !strings.Contains(output.String(), prompt) {
			_, message, err := ws.ReadMessage()
			if err != nil {
				t.Fatalf("waiting for shell prompt: %v: %q", err, output.String())
			}
			output.Write(message)
		}
		out := output.String()
		if strings.Contains(out, "\x1b]133;") {
			t.Fatalf("unexpected shell integration: %q", out)
		}
		return out
	}
	readPrompt()
	if err := ws.WriteMessage(gorillawebsocket.TextMessage, []byte("printf '%s%s\\n' test- output\r")); err != nil {
		t.Fatal(err)
	}
	if out := readPrompt(); !strings.Contains(out, "test-output\r\n") {
		t.Fatalf("unexpected shell output: %q", out)
	}
}

func TestOIDCLoginReusesBrowserCookie(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
			"token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys",
		})
	}))
	t.Cleanup(provider.Close)
	previous := config.Current()
	snapshot := *previous
	snapshot.OIDC = &config.OIDCConfig{
		Enabled: true, IssuerURL: provider.URL, ClientID: "fixture",
		RedirectURL: "https://app.example.test/api/account/oidc/callback",
	}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })
	accountSvc := account.NewService()
	t.Cleanup(accountSvc.Close)
	app := &App{serviceGeneration: &serviceGeneration{accountSvc: accountSvc}}
	login := func(existing *http.Cookie) (*http.Cookie, string) {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/account/oidc/login", nil)
		if existing != nil {
			c.Request.AddCookie(existing)
		}
		app.accountOIDCLogin(c)
		result := w.Result()
		defer result.Body.Close()
		location, err := result.Location()
		if result.StatusCode != http.StatusFound || err != nil {
			t.Fatalf("OIDC login returned %d: %s", result.StatusCode, w.Body.String())
		}
		cookies := result.Cookies()
		if len(cookies) != 1 || cookies[0].Name != "__Host-isrvd-oidc-browser" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Value == "" {
			t.Fatal("missing secure browser binding cookie")
		}
		return cookies[0], location.Query().Get("state")
	}
	first, firstState := login(nil)
	second, secondState := login(first)
	if first.Value != second.Value || firstState == "" || secondState == "" || firstState == secondState {
		t.Fatal("login attempts must share a browser binding but have different states")
	}
}

func TestSPAFallbackSetsDocumentHeaders(t *testing.T) {
	const document = "<!doctype html><html><title>SPA fixture</title></html>"
	app := &App{Engine: gin.New()}
	app.initStaticRoutes(http.FS(fstest.MapFS{"index.html": {Data: []byte(document)}}))
	for _, path := range []string{"/", "/overview"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Body.String() != document {
			t.Fatalf("SPA %s: status=%d, type=%s, body=%q", path, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
		if w.Header().Get("X-Frame-Options") != "DENY" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Fatalf("SPA %s missing framing protections", path)
		}
	}
}

func TestNodePermissionCatalogDoesNotRegisterLocalRoutes(t *testing.T) {
	const nodeKey = "GET /api/node/nodes"
	nodeRoutes := []Route{{Key: nodeKey, Method: http.MethodGet, Path: "/node/nodes", Module: "node", Label: "查询节点列表"}}
	for _, tt := range []struct {
		mode    string
		options StartOptions
	}{
		{mode: "server"},
		{mode: "center", options: StartOptions{PermissionRoutes: nodeRoutes}},
		{mode: "agent", options: StartOptions{AllowEmptyOrigin: true}},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			app := &App{
				Engine: gin.New(), options: tt.options, routeIndex: make(map[string]Route),
				wsConfig: &websocket.ServerConfig{AllowEmptyOrigin: tt.options.AllowEmptyOrigin},
			}
			app.initRoutes()
			if _, ok := app.routeIndex[nodeKey]; ok {
				t.Fatal("node route leaked into the local route index")
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/node/nodes", nil))
			if w.Code != http.StatusNotFound {
				t.Fatalf("local node route returned %d, want 404", w.Code)
			}

			w = httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			app.accountRouteList(c)
			var response struct{ Payload []Route }
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			found := 0
			for _, route := range response.Payload {
				if route.Key == nodeKey && route.Module == "node" && route.Label == nodeRoutes[0].Label && route.Access == AccessPerm {
					found++
				}
			}
			if want := len(tt.options.PermissionRoutes); found != want || len(response.Payload) != len(app.routeIndex)+want {
				t.Fatalf("permission catalog size = %d, node entries = %d, want %d", len(response.Payload), found, want)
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
