package monitor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
)

func TestCollectorConstructorsAndInstantStats(t *testing.T) {
	c := NewCollector(nil, nil)
	if c == nil || c.dataDir == "" || c.hostMonitor.host == nil || c.dockerMonitor.ctr == nil {
		t.Fatalf("NewCollector = %+v", c)
	}
	if got := c.ContainerStatCollectNow(t.Context(), "anything"); got != nil {
		t.Fatalf("collect without Docker = %+v", got)
	}

	withConfig := NewCollectorWithConfig(config.Current(), nil, func(float64, float64, float64) {})
	if withConfig == nil || withConfig.dataDir != c.dataDir || withConfig.hostMonitor.onHost == nil {
		t.Fatalf("NewCollectorWithConfig = %+v", withConfig)
	}

	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.51")
		case strings.HasSuffix(r.URL.Path, "/stats"):
			if strings.Contains(r.URL.Path, "/missing/") {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"cpu_stats":    map[string]any{"online_cpus": 2, "cpu_usage": map[string]any{"total_usage": 100}},
				"memory_stats": map[string]any{"usage": 256, "limit": 1024},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer engine.Close()
	client, err := docker.NewDockerService(&docker.DockerConfig{Host: "tcp://" + strings.TrimPrefix(engine.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	collector := NewCollectorWithConfig(config.Current(), client, nil)
	record := collector.ContainerStatCollectNow(t.Context(), "running")
	if record == nil || record.Ts == 0 || len(record.Data) == 0 {
		t.Fatalf("instant stats = %+v", record)
	}
	if got := collector.ContainerStatCollectNow(t.Context(), "missing"); got != nil {
		t.Fatalf("unavailable container stats = %+v", got)
	}
}
