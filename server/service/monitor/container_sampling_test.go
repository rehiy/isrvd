package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/docker"
)

func TestContainerSamplingDoesNotWaitForSlowPeer(t *testing.T) {
	slowStarted := make(chan struct{})
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.51")
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[{"Id":"slow"},{"Id":"fast-1"},{"Id":"fast-2"},{"Id":"fast-3"},{"Id":"fast-4"}]`))
		case strings.HasSuffix(r.URL.Path, "/containers/slow/stats"):
			close(slowStarted)
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/stats"):
			_, _ = w.Write([]byte(`{"name":"fast","memory_stats":{"usage":100}}`))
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
	collector := &Collector{dockerMonitor: dockerMonitor{docker: client, ctr: NewHistoryStore(t.TempDir(), ContainerPrefix)}}
	defer collector.Stop()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		collector.collectContainers(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()

	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("slow container request did not start")
	}
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ticker.C:
			records, err := collector.History(t.Context(), "fast-4", 60)
			if err != nil {
				t.Fatal(err)
			}
			if len(records) == 1 {
				return
			}
		case <-deadline.C:
			t.Fatal("healthy container was not persisted while its peer was blocked")
		}
	}
}
