package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/apisix"
	"isrvd/server/service/caddy"
	"isrvd/server/service/monitor"
)

func TestMonitorPermissionsAndAvailability(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previous := config.Current()
	cfg := *previous
	server := *cfg.Server
	server.RootDirectory = t.TempDir()
	cfg.Server = &server
	cfg.Monitor = &config.MonitorConfig{Interval: 0}
	cfg.THA = &config.THAConfig{Enabled: true, HeaderName: "X-Test-User", TrustedCIDRs: []string{"127.0.0.1/32"}}
	cfg.Members = map[string]*config.MemberConfig{
		"apisix-reader":   {Username: "apisix-reader", Permissions: []string{"GET /api/monitor/apisix"}},
		"caddy-reader":    {Username: "caddy-reader", Permissions: []string{"GET /api/monitor/caddy"}},
		"swarm-reader":    {Username: "swarm-reader", Permissions: []string{"GET /api/monitor/swarm"}},
		"metrics-reader":  {Username: "metrics-reader", Permissions: []string{"GET /api/metrics/apisix"}},
		"overview-reader": {Username: "overview-reader", Permissions: []string{"GET /api/overview/monitor"}},
		"workload-reader": {Username: "workload-reader", Permissions: []string{"GET /api/overview/monitor", "GET /api/docker/containers"}},
	}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	app := &App{
		Engine: gin.New(), routeIndex: map[string]Route{}, accountSvc: &account.Service{},
		monitorCollector: monitor.NewCollector(nil),
		apisixMonitor:    apisix.NewMonitor(server.RootDirectory, "", 0),
		caddyMonitor:     caddy.NewMonitor(server.RootDirectory, "", 0),
	}
	defer app.monitorCollector.Stop()
	defer app.apisixMonitor.Stop()
	defer app.caddyMonitor.Stop()
	app.availability.Store(&availableServices{probes: map[string]func(context.Context) bool{}})
	group := app.Group("/api")
	group.Use(app.authMiddleware(app.routeIndex), app.permMiddleware(app.routeIndex), app.serviceAvailableMiddleware())
	for _, route := range append(app.defineMonitorRoutes(), app.defineOverviewRoutes()...) {
		app.registerRoute(group, route)
	}
	for _, check := range []struct {
		user, path string
		status     int
	}{
		{"", "/api/monitor/apisix", http.StatusUnauthorized},
		{"metrics-reader", "/api/monitor/apisix", http.StatusForbidden},
		{"metrics-reader", "/api/overview/monitor?type=containers&since=0", http.StatusForbidden},
		{"overview-reader", "/api/overview/monitor?type=containers&since=0", http.StatusForbidden},
		{"workload-reader", "/api/overview/monitor?type=containers&since=0", http.StatusOK},
		{"apisix-reader", "/api/monitor/caddy", http.StatusForbidden},
		{"caddy-reader", "/api/monitor/apisix", http.StatusForbidden},
		{"apisix-reader", "/api/monitor/apisix", http.StatusOK},
		{"caddy-reader", "/api/monitor/caddy?since=3600", http.StatusOK},
		{"caddy-reader", "/api/monitor/swarm", http.StatusForbidden},
		{"swarm-reader", "/api/monitor/swarm", http.StatusServiceUnavailable},
		{"swarm-reader", "/api/monitor/swarm?since=21600", http.StatusServiceUnavailable},
		{"swarm-reader", "/api/monitor/swarm?since=1", http.StatusBadRequest},
		{"apisix-reader", "/api/monitor/apisix?since=-1", http.StatusBadRequest},
		{"apisix-reader", "/api/monitor/apisix?since=abc", http.StatusBadRequest},
		{"apisix-reader", "/api/monitor/apisix?since=1.5", http.StatusBadRequest},
		{"apisix-reader", "/api/monitor/apisix?since=9223372036854775808", http.StatusBadRequest},
		{"caddy-reader", "/api/monitor/caddy?since=-1", http.StatusBadRequest},
		{"caddy-reader", "/api/monitor/caddy?since=abc", http.StatusBadRequest},
		{"caddy-reader", "/api/monitor/caddy?since=1.5", http.StatusBadRequest},
		{"caddy-reader", "/api/monitor/caddy?since=9223372036854775808", http.StatusBadRequest},
	} {
		request := httptest.NewRequest(http.MethodGet, check.path, nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Test-User", check.user)
		response := httptest.NewRecorder()
		app.ServeHTTP(response, request)
		if response.Code != check.status {
			t.Fatalf("%s %s: %d %s", check.user, check.path, response.Code, response.Body.String())
		}
		var body APIResponse
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if check.status == http.StatusOK && (!body.Success || body.Message != "查询成功") {
			t.Fatalf("unexpected success message: %+v", body)
		}
		if check.user == "workload-reader" {
			payload, _ := body.Payload.(map[string]any)
			samples, hasSamples := payload["samples"].([]any)
			if payload["enabled"] != false || !hasSamples || len(samples) != 0 {
				t.Fatalf("unexpected disabled snapshot: %+v", payload)
			}
		}
		if check.status == http.StatusBadRequest && (body.Success || body.Message == "" || body.Message == "监控时间窗口无效") {
			t.Fatalf("binding error details were lost: %+v", body)
		}
	}
	_, modules := GatewayRoutes()
	if !slices.Contains(modules, "monitor") {
		t.Fatal("monitor routes missing from node forwarding")
	}
}
