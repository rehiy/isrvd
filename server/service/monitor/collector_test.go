package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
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
