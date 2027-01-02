package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/system"
)

func middlewareApp(t *testing.T) (*App, map[string]Route) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	previous := config.Current()
	cfg := *previous
	server := *cfg.Server
	server.RootDirectory = t.TempDir()
	cfg.Server = &server
	cfg.THA = &config.THAConfig{Enabled: true, HeaderName: "X-Test-User", TrustedCIDRs: []string{"127.0.0.1/32"}}
	cfg.Members = map[string]*config.MemberConfig{
		"member": {Username: "member", Permissions: []string{"GET /api/secure", "GET /api/extra", "GET /api/secure-extra"}},
		"guest":  {Username: "guest"},
	}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	app := &App{Engine: gin.New(), serviceGeneration: &serviceGeneration{
		accountSvc: &account.Service{},
		auditSvc:   &system.AuditService{},
	}}
	routes := map[string]Route{
		"GET /api/anon":         {Method: "GET", Path: "/anon", Access: AccessAnon},
		"GET /api/login":        {Method: "GET", Path: "/login", Access: AccessAuth},
		"GET /api/secure":       {Method: "GET", Path: "/secure", Access: AccessPerm, Module: "docker", Label: "安全路由"},
		"GET /api/extra":        {Method: "GET", Path: "/extra", Access: AccessPerm, Module: "docker", Label: "额外权限路由", ExtraPerm: "GET /api/secure"},
		"GET /api/skip":         {Method: "GET", Path: "/skip", Access: AccessAnon, Audit: AuditIgnore},
		"POST /api/audit":       {Method: "POST", Path: "/audit", Access: AccessAuth, Audit: AuditAlways},
		"ANY /api/any":          {Method: "ANY", Path: "/any", Access: AccessAnon},
		"GET /api/secure-extra": {Method: "GET", Path: "/secure-extra", Access: AccessPerm, Module: "docker", Label: "额外校验基准"},
		"GET /api/no-perm":      {Method: "GET", Path: "/no-perm", Access: AccessPerm, Module: "docker", Label: "未授权"},
	}
	app.routeIndex = routes
	return app, routes
}

func middlewareRequest(method, target, username string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequest(method, target, nil)
	req.RemoteAddr = "127.0.0.1:1234"
	if username != "" {
		req.Header.Set("X-Test-User", username)
	}
	return req, httptest.NewRecorder()
}

func middlewareEngine(app *App, routes map[string]Route, middlewares ...gin.HandlerFunc) *gin.Engine {
	engine := gin.New()
	engine.Use(middlewares...)
	group := engine.Group("/api")
	ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
	for _, path := range []string{"/anon", "/login", "/secure", "/extra", "/skip", "/audit", "/any", "/unknown", "/secure-extra"} {
		if path == "/audit" {
			group.POST(path, ok)
			continue
		}
		group.GET(path, ok)
	}
	return engine
}

func TestLifecycleMiddlewareBranches(t *testing.T) {
	app := &App{serviceGeneration: &serviceGeneration{}}
	engine := gin.New()
	engine.Use(app.lifecycleMiddleware())
	engine.GET("/ping", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req, w := middlewareRequest(http.MethodGet, "/ping", "")
	engine.ServeHTTP(w, req)
	filerStatus(t, w, http.StatusServiceUnavailable, "服务正在重载")

	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.requestsCtx = parent
	var observed context.Context
	engine = gin.New()
	engine.Use(app.lifecycleMiddleware())
	engine.GET("/ping", func(c *gin.Context) {
		observed = c.Request.Context()
		c.Status(http.StatusNoContent)
	})
	req, w = middlewareRequest(http.MethodGet, "/ping", "")
	engine.ServeHTTP(w, req)
	filerStatus(t, w, http.StatusNoContent, "")
	if observed == nil || observed == parent {
		t.Fatalf("request context was not derived from the service generation: %v", observed)
	}

	// A generation cancellation aborts long-running requests via context.AfterFunc.
	entered := make(chan struct{})
	released := make(chan struct{})
	waitEngine := gin.New()
	waitEngine.Use(app.lifecycleMiddleware())
	waitEngine.GET("/wait", func(c *gin.Context) {
		close(entered)
		<-c.Request.Context().Done()
		close(released)
	})
	req, w = middlewareRequest(http.MethodGet, "/wait", "")
	go waitEngine.ServeHTTP(w, req)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("request did not enter handler")
	}
	cancel()
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("request context was not canceled with the service generation")
	}

	// A canceled generation prevents new requests from acquiring services.
	req, w = middlewareRequest(http.MethodGet, "/ping", "")
	engine.ServeHTTP(w, req)
	filerStatus(t, w, http.StatusServiceUnavailable, "服务正在重载")
}

type readDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline chan time.Time
}

func (r *readDeadlineRecorder) SetReadDeadline(deadline time.Time) error {
	r.deadline <- deadline
	return nil
}

func TestServiceCancellationSetsBodyReadDeadline(t *testing.T) {
	generation, cancel := context.WithCancel(t.Context())
	defer cancel()
	app := &App{requestsCtx: generation}
	engine := gin.New()
	engine.Use(app.lifecycleMiddleware())
	w := &readDeadlineRecorder{ResponseRecorder: httptest.NewRecorder(), deadline: make(chan time.Time, 1)}
	engine.POST("/body", func(c *gin.Context) {
		cancel()
		select {
		case deadline := <-w.deadline:
			if deadline.IsZero() || deadline.After(time.Now()) {
				t.Errorf("request did not receive an immediate read deadline: %v", deadline)
			}
		case <-time.After(time.Second):
			t.Error("request body deadline was not set")
		}
		c.Status(http.StatusNoContent)
	})
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/body", strings.NewReader("{}")))
}

func TestSecurityMiddleware(t *testing.T) {
	engine := gin.New()
	engine.Use(securityMiddleware())
	called := false
	engine.GET("/ping", func(c *gin.Context) {
		called = true
		c.Status(http.StatusNoContent)
	})
	req, w := middlewareRequest(http.MethodGet, "/ping", "")
	engine.ServeHTTP(w, req)
	if !called {
		t.Fatal("c.Next was not called")
	}
	for name, want := range map[string]string{
		"X-Frame-Options":        "DENY",
		"X-Content-Type-Options": "nosniff",
		"X-XSS-Protection":       "1; mode=block",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	} {
		if got := w.Header().Get(name); got != want {
			t.Fatalf("header %s = %q, want %q", name, got, want)
		}
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'self';") {
		t.Fatalf("unexpected Content-Security-Policy: %q", csp)
	}
}

func TestAuthMiddlewareBranches(t *testing.T) {
	app, routes := middlewareApp(t)
	engine := middlewareEngine(app, routes, app.authMiddleware(routes))
	for _, tt := range []struct {
		name, path, user string
		status           int
		message          string
	}{
		{name: "anon without auth", path: "/api/anon", status: http.StatusNoContent},
		{name: "anon with auth", path: "/api/anon", user: "member", status: http.StatusNoContent},
		{name: "anon with unknown user", path: "/api/anon", user: "ghost", status: http.StatusNoContent},
		{name: "protected without auth", path: "/api/secure", status: http.StatusUnauthorized, message: "代理 Header 缺失"},
		{name: "protected with auth", path: "/api/secure", user: "member", status: http.StatusNoContent},
		{name: "unknown route", path: "/api/unknown", user: "member", status: http.StatusNoContent},
		{name: "ANY route", path: "/api/any", status: http.StatusNoContent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, w := middlewareRequest(http.MethodGet, tt.path, tt.user)
			engine.ServeHTTP(w, req)
			filerStatus(t, w, tt.status, tt.message)
		})
	}
}

func TestPermMiddlewareBranches(t *testing.T) {
	app, routes := middlewareApp(t)
	engine := middlewareEngine(app, routes, app.authMiddleware(routes), app.permMiddleware(routes))
	for _, tt := range []struct {
		name, path, user string
		status           int
		message          string
	}{
		{name: "anon allowed", path: "/api/anon", status: http.StatusNoContent},
		{name: "login-only allowed", path: "/api/login", user: "member", status: http.StatusNoContent},
		{name: "unknown path", path: "/api/unknown", user: "member", status: http.StatusForbidden, message: "未授权的访问路径"},
		{name: "permitted", path: "/api/secure", user: "member", status: http.StatusNoContent},
		{name: "missing permission", path: "/api/secure", user: "guest", status: http.StatusForbidden, message: "无"},
		{name: "extra permission", path: "/api/extra", user: "member", status: http.StatusNoContent},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, w := middlewareRequest(http.MethodGet, tt.path, tt.user)
			engine.ServeHTTP(w, req)
			filerStatus(t, w, tt.status, tt.message)
		})
	}

	// Without authMiddleware, the defensive username check rejects protected routes.
	bare := middlewareEngine(app, routes, app.permMiddleware(routes))
	req, w := middlewareRequest(http.MethodGet, "/api/secure", "")
	bare.ServeHTTP(w, req)
	filerStatus(t, w, http.StatusForbidden, "请先登录")
}

func TestCheckRoutePermExtraBranches(t *testing.T) {
	app, routes := middlewareApp(t)
	if err := app.checkRoutePerm("member", "GET", Route{Access: AccessAuth, Module: "docker"}, routes); err != nil {
		t.Fatalf("auth-only route = %v", err)
	}
	if err := app.checkRoutePerm("member", "GET", Route{Access: AccessPerm}, routes); err != nil {
		t.Fatalf("module-less route = %v", err)
	}
	for _, tt := range []struct {
		name  string
		route Route
		want  string
	}{
		{name: "valid extra", route: Route{Access: AccessPerm, Module: "docker", Label: "额外", Path: "/extra", ExtraPerm: "GET /api/secure"}},
		{name: "missing extra key", route: Route{Access: AccessPerm, Module: "docker", Label: "额外", Path: "/extra", ExtraPerm: "GET /api/missing"}, want: "未授权的访问路径"},
		{name: "malformed extra key", route: Route{Access: AccessPerm, Module: "docker", Label: "额外", Path: "/extra", ExtraPerm: "no-space"}, want: "未授权的访问路径"},
		{name: "forbidden extra", route: Route{Access: AccessPerm, Module: "docker", Label: "额外", Path: "/extra", ExtraPerm: "GET /api/no-perm"}, want: "无"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := app.checkRoutePerm("member", "GET", tt.route, routes)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("member should have the base permission: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
	if err := app.checkRoutePerm("member", "GET", Route{Access: AccessPerm, Module: "docker", Label: "额外", Path: "/extra", ExtraPerm: "GET /api/secure-extra"}, routes); err != nil {
		t.Fatalf("extra permission granted to member = %v", err)
	}
}

func TestAuditMiddlewareBranches(t *testing.T) {
	app, routes := middlewareApp(t)
	engine := middlewareEngine(app, routes, app.auditMiddleware(routes))
	req, w := middlewareRequest(http.MethodGet, "/api/skip", "")
	engine.ServeHTTP(w, req)
	if got := len(app.auditSvc.LogList("", 0)); got != 0 {
		t.Fatalf("ignored route produced %d audit entries", got)
	}
	req, w = middlewareRequest(http.MethodPost, "/api/audit", "")
	req.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(w, req)
	if got := len(app.auditSvc.LogList("", 0)); got != 1 {
		t.Fatalf("audit entries = %d, want 1", got)
	}
	entry := app.auditSvc.LogList("", 0)[0]
	if entry.Method != "POST" || entry.StatusCode != http.StatusNoContent {
		t.Fatalf("audit entry = %+v", entry)
	}

	// WebSocket upgrade requests skip body reads and record a WS entry.
	req, w = middlewareRequest(http.MethodGet, "/api/audit", "")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	engine.ServeHTTP(w, req)
	entries := app.auditSvc.LogList("", 0)
	if len(entries) != 2 {
		t.Fatalf("entries after websocket = %d", len(entries))
	}
	if entries[0].Method != "WS" {
		t.Fatalf("websocket audit entry = %+v", entries[0])
	}
}

func TestRemoteDesktopRequiresIndependentPermission(t *testing.T) {
	app, _ := middlewareApp(t)
	cfg := *config.Current()
	cfg.Members = map[string]*config.MemberConfig{
		"ssh": {Username: "ssh", Permissions: []string{"GET /api/remote/ssh/:id"}},
		"rdp": {Username: "rdp", Permissions: []string{"GET /api/remote/rdp/:id"}},
	}
	config.Publish(&cfg)

	app.routeIndex = make(map[string]Route)
	engine := gin.New()
	engine.Use(app.authMiddleware(app.routeIndex), app.permMiddleware(app.routeIndex))
	group := engine.Group("/api")
	for _, route := range app.defineRemoteRoutes() {
		if route.Path != "/remote/rdp/:id" && route.Path != "/remote/ssh/:id" {
			continue
		}
		route.Handler = func(c *gin.Context) { c.Status(http.StatusNoContent) }
		app.registerRoute(group, route)
	}
	for _, tt := range []struct {
		user, path string
		status     int
	}{
		{path: "/api/remote/rdp/fixture", status: http.StatusUnauthorized},
		{user: "ssh", path: "/api/remote/rdp/fixture", status: http.StatusForbidden},
		{user: "rdp", path: "/api/remote/ssh/fixture", status: http.StatusForbidden},
		{user: "rdp", path: "/api/remote/rdp/fixture", status: http.StatusNoContent},
		{user: "ssh", path: "/api/remote/ssh/fixture", status: http.StatusNoContent},
	} {
		req, w := middlewareRequest(http.MethodGet, tt.path, tt.user)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		engine.ServeHTTP(w, req)
		filerStatus(t, w, tt.status, "")
	}
}
