package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"isrvd/pkgs/docker"
)

func TestDisabledCollectorRestoresAndRetainsHistory(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	dir := t.TempDir()
	seed := newApisixMonitor(dir, server.URL, 0)
	record := storedApisixRecord{Target: seed.target, ApisixRecord: ApisixRecord{Ts: time.Now().Unix(), Epoch: "old", Data: ApisixValues{ActiveConnections: finiteMetricValue(2)}}}
	if err := seed.store.append(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	seed.store.close()
	var oldPaths []string
	for _, prefix := range []string{HostPrefix, ContainerPrefix, ApisixPrefix, CaddyPrefix} {
		path := filepath.Join(dir, prefix+"_"+time.Now().AddDate(0, 0, -10).Format("2006-01-02")+".jsonl")
		if err := os.WriteFile(path, []byte("\n"), 0600); err != nil {
			t.Fatal(err)
		}
		oldPaths = append(oldPaths, path)
	}
	c := &Collector{dataDir: dir, apisix: newApisixMonitor(dir, server.URL, 0)}
	defer c.Stop()
	if c.apisix.latest != nil || c.apisix.store.store != nil {
		t.Fatal("constructor restored history synchronously")
	}
	c.Start(context.Background())
	deadline := time.Now().Add(time.Second)
	for {
		resp, err := c.ApisixMonitor(context.Background(), 0)
		if err != nil {
			t.Fatal(err)
		}
		cleaned := true
		for _, path := range oldPaths {
			_, err := os.Stat(path)
			cleaned = cleaned && os.IsNotExist(err)
		}
		if cleaned && resp.Latest != nil && resp.StorageState == "ready" {
			if resp.State != "disabled" || !resp.Stale {
				t.Fatal("disabled state was not preserved")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("disabled collector did not restore and clean history")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() != 0 {
		t.Fatal("disabled collector scraped the gateway")
	}
}

func TestIndependentMonitoringAndCancellation(t *testing.T) {
	apisixStarted, caddyStarted := make(chan struct{}, 1), make(chan struct{}, 1)
	apisix := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apisixStarted <- struct{}{}
		<-r.Context().Done()
	}))
	defer apisix.Close()
	caddy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(caddyFixture(0))
		caddyStarted <- struct{}{}
	}))
	defer caddy.Close()
	dir := t.TempDir()
	c := &Collector{dataDir: dir, interval: 5 * time.Second, apisix: newApisixMonitor(dir, apisix.URL, 5), caddy: newCaddyMonitor(dir, caddy.URL, 5)}
	defer c.Stop()
	c.Start(context.Background())
	for _, started := range []chan struct{}{apisixStarted, caddyStarted} {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("one service blocked the other collector")
		}
	}
	done := make(chan struct{})
	go func() { c.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("stop did not cancel the in-flight scrape")
	}
	c.Stop()
	c.Start(context.Background())
	if c.cancel != nil {
		t.Fatal("closed collector restarted")
	}
	if c.apisix.store == c.caddy.store {
		t.Fatal("services share a store")
	}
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
		dataDir: dir, docker: client, host: newHistoryStore(dir, HostPrefix),
		ctr: newHistoryStore(dir, ContainerPrefix), interval: 15 * time.Second,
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
	collector := &Collector{docker: client, ctr: newHistoryStore(t.TempDir(), ContainerPrefix)}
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
