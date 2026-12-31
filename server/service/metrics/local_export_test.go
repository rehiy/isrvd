package metrics

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
	"isrvd/server/service/monitor"
)

func TestHostExportReadsExistingHistoryWithoutSampling(t *testing.T) {
	root := t.TempDir()
	previous := config.Current()
	cfg := *previous
	server := *cfg.Server
	server.RootDirectory = root
	cfg.Server = &server
	cfg.Monitor = &config.MonitorConfig{}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	collector := monitor.NewCollector(config.Current(), nil, nil)
	t.Cleanup(collector.Stop)
	store := monitor.NewHistoryStore(filepath.Join(root, "monitor"), monitor.HostPrefix)
	defer store.Close()
	record := monitor.Record{Ts: time.Now().Unix(), Data: []byte(`{"system":{"memoryTotal":256,"memoryUsed":64}}`)}
	if err := store.Append(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	metrics, err := HostMetricsText(t.Context(), collector)
	if err != nil || !strings.Contains(string(metrics), "isrvd_host_memory_used_bytes 64\n") {
		t.Fatalf("host metrics from persisted history: %s (%v)", metrics, err)
	}
}

func TestContainersExportReadsExistingHistoryWithoutSampling(t *testing.T) {
	root := t.TempDir()
	previous := config.Current()
	cfg := *previous
	server := *cfg.Server
	server.RootDirectory = root
	cfg.Server = &server
	cfg.Monitor = &config.MonitorConfig{}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	collector := monitor.NewCollector(config.Current(), nil, nil)
	t.Cleanup(collector.Stop)
	store := monitor.NewHistoryStore(filepath.Join(root, "monitor"), monitor.ContainerPrefix)
	defer store.Close()
	now := time.Now().Unix()
	for _, record := range []monitor.Record{
		{Ts: now - 2, ContainerID: "legacy", Data: []byte(`{"name":"/example","memory_stats":{"usage":128,"limit":1024,"stats":{"inactive_file":28}},"future_field":true}`)},
		{Ts: now - 1, ContainerID: "legacy", Data: []byte(`{"memory_stats":42}`)},
	} {
		if err := store.Append(t.Context(), record); err != nil {
			t.Fatal(err)
		}
	}
	text, err := ContainersMetricsText(t.Context(), collector)
	if err != nil || !strings.Contains(string(text), `isrvd_container_memory_usage_bytes{name="example",id="legacy"} 100`+"\n") {
		t.Fatalf("container metrics from persisted history: %s (%v)", text, err)
	}
}
