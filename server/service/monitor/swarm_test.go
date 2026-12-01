package monitor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
)

func TestSwarmResourcesReadsOnlyLocalRunningTasksOnWorker(t *testing.T) {
	labels := map[string]string{
		"com.docker.swarm.service.id": "service", "com.docker.swarm.node.id": "worker", "com.docker.swarm.task.id": "task",
	}
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.51")
		case strings.HasSuffix(r.URL.Path, "/info"):
			_, _ = w.Write([]byte(`{"Swarm":{"NodeID":"worker","LocalNodeState":"active","ControlAvailable":false}}`))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_ = json.NewEncoder(w).Encode([]container.Summary{
				{ID: "running", State: "running", Labels: labels},
				{ID: "stopped", State: "exited", Labels: labels},
				{ID: "unmanaged", State: "running"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(engine.Close)
	client, err := docker.NewDockerService(&docker.DockerConfig{Host: strings.Replace(engine.URL, "http://", "tcp://", 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	dir := t.TempDir()
	writer := openStore(dir, ContainerPrefix)
	if writer == nil {
		t.Fatal("open test monitor store")
	}
	for _, id := range []string{"running", "stopped", "unmanaged"} {
		if err := writer.Append(statsRecord{Ts: time.Now().Unix(), ContainerID: id, Data: &container.StatsResponse{
			MemoryStats: container.MemoryStats{Usage: 100, Limit: 200},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader := openStore(dir, ContainerPrefix)
	if reader == nil {
		t.Fatal("read test monitor store")
	}
	t.Cleanup(func() { closeStore(reader) })
	collector := &Collector{docker: client, ctr: reader, index: newRecordIndex(), interval: 15 * time.Second}
	result, err := collector.SwarmResources(t.Context(), 300)
	if err != nil || result.NodeID != "worker" || len(result.Services) != 1 {
		t.Fatalf("worker resources: %+v (%v)", result, err)
	}
	latest := result.Services[0].Latest
	if latest.MemorySamples != 1 || latest.MemoryBytes != 100 || latest.CPUSamples != 0 {
		t.Fatalf("unexpected local replica total: %+v", latest)
	}
}

func TestSwarmResourceHistoryUsesLatestSamplePerReplica(t *testing.T) {
	dir := t.TempDir()
	writer := openStore(dir, ContainerPrefix)
	if writer == nil {
		t.Fatal("open test monitor store")
	}
	now := time.Now().Truncate(time.Minute).Add(40 * time.Second).Unix()
	bucket := now / 60 * 60
	sample := func(id string, ts int64, cpu, memory uint64) statsRecord {
		return statsRecord{Ts: ts, ContainerID: id, Data: &container.StatsResponse{
			CPUStats:    container.CPUStats{OnlineCPUs: 4, SystemUsage: 200, CPUUsage: container.CPUUsage{TotalUsage: cpu}},
			PreCPUStats: container.CPUStats{SystemUsage: 100, CPUUsage: container.CPUUsage{TotalUsage: 10}},
			MemoryStats: container.MemoryStats{Usage: memory, Limit: 1024, Stats: map[string]uint64{"inactive_file": 20}},
		}}
	}
	retired := sample("deleted-container", bucket-10, 20, 100)
	retired.Swarm = &SwarmReplica{ServiceID: "service", TaskID: "task-old", NodeID: "worker"}
	foreign := sample("other-node", bucket-8, 40, 200)
	foreign.Swarm = &SwarmReplica{ServiceID: "service", TaskID: "task-foreign", NodeID: "foreign"}
	for _, record := range []statsRecord{
		retired,
		foreign,
		sample("replica-a", bucket+5, 20, 100),
		sample("replica-b", bucket+8, 10, 200),
		sample("replica-a", bucket+15, 35, 120),
		sample("other-service", bucket+20, 15, 999),
	} {
		if err := writer.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader := openStore(dir, ContainerPrefix)
	if reader == nil {
		t.Fatal("read test monitor store")
	}
	t.Cleanup(func() { closeStore(reader) })
	services := map[string]*SwarmServiceResources{}
	if err := readSwarmResourceHistory(t.Context(), reader, map[string]*SwarmReplica{
		"replica-a": {ServiceID: "service", TaskID: "task-a", NodeID: "worker"},
		"replica-b": {ServiceID: "service", TaskID: "task-b", NodeID: "worker"},
	}, services, "worker", now, 300); err != nil {
		t.Fatal(err)
	}
	if services["service"] == nil || len(services["service"].History) != 2 {
		t.Fatalf("missing service history: %+v", services)
	}
	for _, point := range services["service"].History {
		switch point.Ts {
		case bucket:
			if point.CPUCores != 1 || point.MemoryBytes != 280 || !slices.Equal(point.CPUTasks, []string{"task-a", "task-b"}) ||
				!slices.Equal(point.MemoryTasks, point.CPUTasks) {
				t.Fatalf("latest bucket: %+v", point)
			}
		case bucket - 60:
			if !slices.Equal(point.CPUTasks, []string{"task-old"}) || point.MemoryBytes != 80 {
				t.Fatalf("retired container's history must survive: %+v", point)
			}
		default:
			t.Fatalf("unexpected bucket: %+v", point)
		}
	}
}

func TestSwarmResourceSampleKeepsZeroSeparateFromMissing(t *testing.T) {
	record := statsRecord{Ts: 10, Data: &container.StatsResponse{MemoryStats: container.MemoryStats{Limit: 100}}}
	point := swarmResourceSample(record)
	if point.CPUSamples != 0 || point.MemorySamples != 1 || point.MemoryBytes != 0 {
		t.Fatalf("missing CPU and known zero memory: %+v", point)
	}
}
