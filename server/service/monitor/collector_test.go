package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/docker"
	"isrvd/server/internal/monitoring"
)

func TestDisabledCollectorPrunesLocalHistory(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().AddDate(0, 0, -10).Format("2006-01-02")
	for _, prefix := range []string{HostPrefix, ContainerPrefix, "apisix", "caddy"} {
		if err := os.WriteFile(filepath.Join(dir, prefix+"_"+old+".jsonl"), []byte("\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := &Collector{dataDir: dir}
	t.Cleanup(c.Stop)
	c.Start(t.Context())
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, host := os.Stat(filepath.Join(dir, HostPrefix+"_"+old+".jsonl"))
		_, container := os.Stat(filepath.Join(dir, ContainerPrefix+"_"+old+".jsonl"))
		if os.IsNotExist(host) && os.IsNotExist(container) {
			for _, prefix := range []string{"apisix", "caddy"} {
				if _, err := os.Stat(filepath.Join(dir, prefix+"_"+old+".jsonl")); err != nil {
					t.Fatalf("local collector touched %s history: %v", prefix, err)
				}
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("disabled collector did not clean local history")
}

func TestHostSamplingContinuesWhileDockerIsBlocked(t *testing.T) {
	listStarted, listFinished := make(chan struct{}), make(chan struct{})
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.51")
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			close(listStarted)
			<-r.Context().Done()
			close(listFinished)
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
	dir := t.TempDir()
	collector := &Collector{
		dataDir: dir, docker: client, host: monitoring.NewHistoryStore(dir, HostPrefix),
		ctr: monitoring.NewHistoryStore(dir, ContainerPrefix), interval: 15 * time.Second,
	}
	defer collector.Stop()
	collector.Start(t.Context())
	select {
	case <-listStarted:
	case <-time.After(containerSampleTimeout):
		t.Fatal("Docker list request did not start")
	}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(containerSampleTimeout)
	defer deadline.Stop()
	for {
		select {
		case <-listFinished:
			t.Fatal("host sample was not available while Docker was blocked")
		case <-ticker.C:
			record, err := collector.latestHost(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if record != nil {
				return
			}
		case <-deadline.C:
			t.Fatal("host sample was not saved before the Docker timeout")
		}
	}
}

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
	collector := &Collector{docker: client, ctr: monitoring.NewHistoryStore(t.TempDir(), ContainerPrefix)}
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
