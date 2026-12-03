package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
	"isrvd/server/service/account"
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
		"apisix-reader":    {Username: "apisix-reader", Permissions: []string{"GET /api/monitor/apisix"}},
		"caddy-reader":     {Username: "caddy-reader", Permissions: []string{"GET /api/monitor/caddy"}},
		"metrics-reader":   {Username: "metrics-reader", Permissions: []string{"GET /api/metrics/apisix"}},
		"overview-reader":  {Username: "overview-reader", Permissions: []string{"GET /api/overview/version"}},
		"host-reader":      {Username: "host-reader", Permissions: []string{"GET /api/monitor/host"}},
		"container-reader": {Username: "container-reader", Permissions: []string{"GET /api/monitor/container"}},
		"snapshot-reader":  {Username: "snapshot-reader", Permissions: []string{"GET /api/monitor/containers"}},
		"docker-reader":    {Username: "docker-reader", Permissions: []string{"GET /api/docker/containers"}},
		"workload-reader":  {Username: "workload-reader", Permissions: []string{"GET /api/monitor/containers", "GET /api/docker/containers"}},
	}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	app := &App{
		Engine: gin.New(), routeIndex: map[string]Route{},
		serviceGeneration: &serviceGeneration{
			accountSvc:       &account.Service{},
			monitorCollector: monitor.NewCollector(nil, nil),
			apisixMonitor:    monitor.NewApisixMonitor(server.RootDirectory, "", 0),
			caddyMonitor:     monitor.NewCaddyMonitor(server.RootDirectory, "", 0),
		},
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
	app.routeIndex["GET /api/docker/containers"] = Route{Method: "GET", Path: "/docker/containers", Module: "docker", Label: "查询容器列表"}
	for _, check := range []struct {
		user, path string
		status     int
	}{
		{"", "/api/monitor/apisix", http.StatusUnauthorized},
		{"metrics-reader", "/api/monitor/apisix", http.StatusForbidden},
		{"", "/api/monitor/host", http.StatusUnauthorized},
		{"", "/api/monitor/container?id=test", http.StatusUnauthorized},
		{"", "/api/monitor/containers", http.StatusUnauthorized},
		{"metrics-reader", "/api/monitor/containers", http.StatusForbidden},
		{"overview-reader", "/api/monitor/host", http.StatusForbidden},
		{"overview-reader", "/api/monitor/containers", http.StatusForbidden},
		{"host-reader", "/api/monitor/container?id=test", http.StatusForbidden},
		{"host-reader", "/api/monitor/containers", http.StatusForbidden},
		{"container-reader", "/api/monitor/host", http.StatusForbidden},
		{"container-reader", "/api/monitor/containers", http.StatusForbidden},
		{"snapshot-reader", "/api/monitor/containers", http.StatusForbidden},
		{"docker-reader", "/api/monitor/containers", http.StatusForbidden},
		{"workload-reader", "/api/monitor/containers", http.StatusOK},
		{"container-reader", "/api/monitor/container?id=test&since=0", http.StatusOK},
		{"container-reader", "/api/monitor/container", http.StatusBadRequest},
		{"container-reader", "/api/monitor/container?since=0", http.StatusBadRequest},
		{"apisix-reader", "/api/monitor/caddy", http.StatusForbidden},
		{"caddy-reader", "/api/monitor/apisix", http.StatusForbidden},
		{"apisix-reader", "/api/monitor/apisix", http.StatusOK},
		{"caddy-reader", "/api/monitor/caddy?since=3600", http.StatusOK},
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
		if check.status == http.StatusOK && (!body.Success || (body.Message != "查询成功" && body.Message != "ok")) {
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
	modules := GatewayNodeModules()
	if !slices.Contains(modules, "monitor") {
		t.Fatal("monitor routes missing from node forwarding")
	}
	for _, route := range app.defineOverviewRoutes() {
		if route.Path == "/overview/monitor" {
			t.Fatal("overview must not expose monitoring")
		}
	}
}

func TestMonitorHistoryWindow(t *testing.T) {
	for _, check := range []struct {
		query string
		want  int64
	}{
		{"", 3600}, {"?since=0", 0}, {"?since=300", 300},
		{"?since=invalid", 3600}, {"?since=-1", 3600}, {"?since=1.5", 3600},
		{"?since=9223372036854775808", 3600},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/"+check.query, nil)
		if got := monitorHistoryWindow(c); got != check.want {
			t.Fatalf("%s: window = %d, want %d", check.query, got, check.want)
		}
	}
}

func TestResourceMonitorHistoryWithoutDocker(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "monitor")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	id := strings.Repeat("a", 64)
	for prefix, record := range map[string]monitor.Record{
		monitor.HostPrefix: {Ts: now.Unix() - 5, Data: json.RawMessage(`{"system":{"hostName":"test-host"},"legacyField":true}`)},
		monitor.ContainerPrefix: {
			Ts: now.Unix() - 5, ContainerID: id, Data: json.RawMessage(`{"name":"/test-container","legacyField":true}`),
			Swarm: &docker.SwarmTaskIdentity{ServiceID: "service", TaskID: "task", NodeID: "node"},
		},
	} {
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, prefix+"_"+now.Add(-5*time.Second).Format("2006-01-02")+".jsonl")
		if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	previous := config.Current()
	cfg := *previous
	server := *cfg.Server
	server.RootDirectory = root
	cfg.Server = &server
	cfg.Monitor = &config.MonitorConfig{Interval: 0}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	app := &App{serviceGeneration: &serviceGeneration{monitorCollector: monitor.NewCollector(nil, nil)}}
	t.Cleanup(app.monitorCollector.Stop)
	app.Engine = gin.New()
	for _, route := range app.defineMonitorRoutes() {
		app.GET("/api"+route.Path, route.Handler)
	}
	for _, check := range []struct {
		path, containerID string
		status            int
		cancel            bool
	}{
		{"/api/monitor/host", "", http.StatusOK, false},
		{"/api/monitor/host?since=invalid", "", http.StatusOK, false},
		{"/api/monitor/host?since=-1", "", http.StatusOK, false},
		{"/api/monitor/host?since=9223372036854775808", "", http.StatusOK, false},
		{"/api/monitor/host?since=60&id=" + id + "&name=test-container", "", http.StatusOK, false},
		{"/api/monitor/container?id=" + id + "&since=60", id, http.StatusOK, false},
		{"/api/monitor/container?id=" + id[:12], id, http.StatusOK, false},
		{"/api/monitor/container?id=" + id + "&name=test-container", "", http.StatusInternalServerError, false},
		{"/api/monitor/host?since=60", "", http.StatusInternalServerError, true},
		{"/api/monitor/container?id=" + id, "", http.StatusInternalServerError, true},
	} {
		request := httptest.NewRequest(http.MethodGet, check.path, nil)
		if check.cancel {
			ctx, cancel := context.WithCancel(request.Context())
			cancel()
			request = request.WithContext(ctx)
		}
		response := httptest.NewRecorder()
		app.ServeHTTP(response, request)
		if response.Code != check.status {
			t.Fatalf("%s: %d %s", check.path, response.Code, response.Body.String())
		}
		if check.status != http.StatusOK {
			continue
		}
		var body struct {
			Payload []map[string]json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Payload) != 1 || string(body.Payload[0]["ts"]) != strconv.FormatInt(now.Unix()-5, 10) {
			t.Fatalf("%s: unexpected records: %+v", check.path, body.Payload)
		}
		point := body.Payload[0]
		if !strings.Contains(string(point["data"]), `"legacyField":true`) {
			t.Fatalf("%s: history dropped an unmodeled data field: %s", check.path, point["data"])
		}
		if check.containerID == "" {
			if len(point) != 2 {
				t.Fatalf("%s: host record should omit container and Swarm fields: %s", check.path, response.Body.String())
			}
		} else {
			var swarm map[string]string
			if err := json.Unmarshal(point["swarm"], &swarm); err != nil ||
				len(point) != 4 || string(point["container_id"]) != strconv.Quote(check.containerID) ||
				len(swarm) != 3 || swarm["serviceID"] != "service" || swarm["taskID"] != "task" || swarm["nodeID"] != "node" {
				t.Fatalf("%s: unexpected container record: %s (%v)", check.path, response.Body.String(), err)
			}
		}
	}
	for path, want := range map[string]string{
		"/api/monitor/container?id=" + id + "&since=0":         "null",
		"/api/monitor/container?id=" + strings.Repeat("b", 64): "[]",
		"/api/monitor/container?id=missing":                    "null",
	} {
		response := httptest.NewRecorder()
		app.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		var body struct {
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != http.StatusOK || string(body.Payload) != want {
			t.Fatalf("%s: want payload %s, got %d %s (%v)", path, want, response.Code, response.Body.String(), err)
		}
	}
	app.monitorCollector.Stop()
	app.monitorCollector = nil
	for _, path := range []string{"host", "container?id=" + id, "containers"} {
		response := httptest.NewRecorder()
		app.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/monitor/"+path, nil))
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: collector unavailable returned %d", path, response.Code)
		}
	}
}
