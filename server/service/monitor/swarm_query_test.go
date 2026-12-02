package monitor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
	svcDocker "isrvd/server/service/docker"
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
	samples := resourceSamples{}
	for _, id := range []string{"running", "stopped", "unmanaged"} {
		samples = append(samples, svcDocker.ContainerSample{Ts: time.Now().Unix(), ContainerID: id, Data: &container.StatsResponse{
			MemoryStats: container.MemoryStats{Usage: 100, Limit: 200},
		}})
	}
	result, err := NewSwarmResourceMonitor(client, samples).Inspect(t.Context(), 300)
	if err != nil || result.NodeID != "worker" || len(result.Services) != 1 {
		t.Fatalf("worker resources: %+v (%v)", result, err)
	}
	latest := result.Services[0].Latest
	if latest.MemorySamples != 1 || latest.MemoryBytes != 100 || latest.CPUSamples != 0 {
		t.Fatalf("unexpected local replica total: %+v", latest)
	}
}

type resourceSamples []svcDocker.ContainerSample

func (samples resourceSamples) LatestContainerSamples(context.Context, time.Time) ([]svcDocker.ContainerSample, error) {
	return samples, nil
}

func (samples resourceSamples) ScanContainerSamples(ctx context.Context, cutoff int64, visit func(Record)) error {
	for _, sample := range samples {
		if sample.Ts < cutoff {
			continue
		}
		data, err := json.Marshal(sample.Data)
		if err != nil {
			return err
		}
		visit(Record{
			Ts: sample.Ts, Data: data, ContainerID: sample.ContainerID, Swarm: sample.Swarm,
		})
	}
	return ctx.Err()
}
