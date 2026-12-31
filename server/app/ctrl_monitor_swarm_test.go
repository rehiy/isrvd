package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/monitor"
	"isrvd/server/service/swarm"
)

func TestMonitorSwarmRouteOnWorker(t *testing.T) {
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.51")
		case strings.HasSuffix(r.URL.Path, "/info"):
			_, _ = w.Write([]byte(`{"Swarm":{"NodeID":"worker","LocalNodeState":"active","ControlAvailable":false}}`))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		default:
			t.Errorf("unexpected Docker request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(engine.Close)
	client, err := docker.NewDockerService(&docker.DockerConfig{Host: strings.Replace(engine.URL, "http://", "tcp://", 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	gin.SetMode(gin.TestMode)
	previous := config.Current()
	cfg := *previous
	server := *cfg.Server
	server.RootDirectory = t.TempDir()
	cfg.Server = &server
	cfg.Monitor = &config.MonitorConfig{Interval: 0}
	cfg.THA = &config.THAConfig{Enabled: true, HeaderName: "X-Test-User", TrustedCIDRs: []string{"127.0.0.1/32"}}
	cfg.Members = map[string]*config.MemberConfig{
		"resource-reader": {Username: "resource-reader", Permissions: []string{"GET /api/monitor/swarm"}},
		"task-reader":     {Username: "task-reader", Permissions: []string{"GET /api/swarm/tasks"}},
	}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })

	// 使用原有的 JSONL 字段，保留已删除容器的任务身份。
	history := monitor.NewHistoryStore(filepath.Join(server.RootDirectory, "monitor"), monitor.ContainerPrefix)
	record := json.RawMessage(fmt.Sprintf(`{"ts":%d,"container_id":"removed","data":{"memory_stats":{"usage":100,"limit":200}},"swarm":{"serviceID":"service","taskID":"task","nodeID":"worker"}}`, time.Now().Unix()))
	if err := history.Append(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	history.Close()

	collector := monitor.NewCollector(config.Current(), client, nil)
	t.Cleanup(collector.Stop)
	app := &App{
		Engine: gin.New(), routeIndex: map[string]Route{},
		serviceGeneration: &serviceGeneration{
			accountSvc:   &account.Service{},
			swarmMonitor: monitor.NewSwarmResourceMonitor(client, collector),
		},
	}
	group := app.Group("/api")
	group.Use(app.authMiddleware(app.routeIndex), app.permMiddleware(app.routeIndex), app.serviceAvailableMiddleware())
	for _, route := range app.collectRoutes() {
		app.registerRoute(group, route)
	}
	if route := app.routeIndex["GET /api/monitor/swarm"]; route.Module != "monitor" {
		t.Fatalf("unexpected Swarm resource permission module: %q", route.Module)
	}
	for _, check := range []struct {
		user, path string
		docker     bool
		status     int
	}{
		{"resource-reader", "/api/monitor/swarm", false, http.StatusServiceUnavailable},
		{"resource-reader", "/api/monitor/swarm?since=300", true, http.StatusOK},
		{"resource-reader", "/api/monitor/swarm?since=1", true, http.StatusBadRequest},
		{"task-reader", "/api/monitor/swarm", true, http.StatusForbidden},
		{"task-reader", "/api/swarm/tasks", true, http.StatusServiceUnavailable},
		{"resource-reader", "/api/swarm/resources", true, http.StatusNotFound},
	} {
		available := &availableServices{probes: map[string]func(context.Context) bool{}}
		if check.docker {
			available.markReady("docker", nil)
		}
		app.availability.Store(available)
		request := httptest.NewRequest(http.MethodGet, check.path, nil)
		request.RemoteAddr = "127.0.0.1:12345"
		request.Header.Set("X-Test-User", check.user)
		response := httptest.NewRecorder()
		app.ServeHTTP(response, request)
		if response.Code != check.status {
			t.Fatalf("%s %s: %d %s", check.user, check.path, response.Code, response.Body)
		}
		if check.status == http.StatusOK {
			var body struct {
				Payload swarm.SwarmResourcesResult `json:"payload"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			services := body.Payload.Services
			if body.Payload.NodeID != "worker" || len(services) != 1 || services[0].ID != "service" ||
				len(services[0].History) != 1 || services[0].History[0].MemoryBytes != 100 {
				t.Fatalf("unexpected Worker resources: %+v", body.Payload)
			}
		}
	}
}
