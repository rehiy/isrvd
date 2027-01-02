package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rehiy/libgo/websocket"

	"isrvd/server/config"
	"isrvd/server/service/cron"
	"isrvd/server/service/metrics"
	"isrvd/server/service/notify"
)

type gatewayProbeTransport func(*http.Request) (*http.Response, error)

func (f gatewayProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestReloadProbesBeforeInterruptingRequests(t *testing.T) {
	previous := config.Current()
	t.Cleanup(func() { config.Publish(previous) })
	dir := t.TempDir()
	filename := filepath.Join(dir, "config.yml")
	t.Setenv("ISRVD_CONFIG", filename)
	t.Setenv("ISRVD_MODE", config.ModeServer)
	writeConfig := func(host string) {
		t.Helper()
		data := fmt.Sprintf("schema:\n  version: %d\nserver:\n  rootDirectory: %q\n  jwtSecret: test-jwt-key-at-least-thirty-two-bytes\n  dataSecret: test-data-key-at-least-thirty-two-bytes\ndocker:\n  host: unix://%s\napisix:\n  adminUrl: https://%s\nmonitor:\n  interval: 0\n", config.SchemaVersion, dir, filepath.Join(dir, "docker.sock"), host)
		if err := os.WriteFile(filename, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeConfig("old.example.test")
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := config.Close(); err != nil {
			t.Error(err)
		}
	})
	oldCfg := config.Current()
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	probing := make(chan struct{})
	continueProbe := make(chan struct{})
	probingLatest := make(chan struct{})
	continueLatest := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	http.DefaultTransport = gatewayProbeTransport(func(r *http.Request) (*http.Response, error) {
		var ready, proceed chan struct{}
		switch r.URL.Host {
		case "candidate.example.test":
			ready, proceed = probing, continueProbe
		case "latest.example.test":
			ready, proceed = probingLatest, continueLatest
		}
		if ready != nil {
			close(ready)
			select {
			case <-proceed:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"list":[]}`)), Header: make(http.Header)}, nil
	})
	oldCtx, stopOld := context.WithCancel(ctx)
	oldMetrics := metrics.NewService(false, nil)
	app := &App{
		lifecycleCtx: ctx, cronRuntime: cron.NewRuntime(), wsConfig: &websocket.ServerConfig{},
		serviceGeneration: &serviceGeneration{cfg: oldCfg, ctx: oldCtx, cancel: stopOld, metricsSvc: oldMetrics},
	}
	app.resetRequestContext()
	writeConfig("candidate.example.test")
	done := make(chan struct{})
	go func() { defer close(done); app.reload(ctx, false) }()
	defer func() {
		cancel()
		<-done
		app.retireServices(app.serviceGeneration)
		app.cleanupWG.Wait()
		select {
		case <-config.ReloadCh:
		default:
		}
	}()
	select {
	case <-probing:
	case <-time.After(5 * time.Second):
		t.Fatal("candidate was not probed")
	}
	request := app.tryLockRequestServices()
	if request == nil {
		t.Fatal("preflight blocked requests")
	}
	app.servicesMu.RUnlock()
	if config.Current() != oldCfg {
		t.Fatal("candidate was published before its probe finished")
	}
	writeConfig("latest.example.test")
	close(continueProbe)
	select {
	case <-probingLatest:
	case <-time.After(5 * time.Second):
		t.Fatal("latest candidate was not probed")
	}
	if retained := app.tryLockRequestServices(); retained != request {
		if retained != nil {
			app.servicesMu.RUnlock()
		}
		t.Fatal("rejecting a stale candidate canceled or replaced the old request context")
	}
	defer func() {
		if request != nil {
			app.servicesMu.RUnlock()
		}
	}()
	close(continueLatest)
	select {
	case <-request.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("accepted reload did not cancel the old request")
	}
	if err := config.Update(context.Background(), func(*config.Snapshot) error { return nil }); !errors.Is(err, config.ErrReloadPending) {
		t.Fatalf("configuration write during request drain returned %v", err)
	}
	writeConfig("during-drain.example.test")
	app.servicesMu.RUnlock()
	request = nil
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("reload did not finish")
	}
	if got := app.cfg.Apisix.AdminURL; got != "https://during-drain.example.test" || app.cfg != config.Current() {
		t.Fatalf("installed a stale candidate: %q", got)
	}
	if app.metricsSvc == nil || app.metricsSvc == oldMetrics {
		t.Fatal("reload did not construct the metrics service for the new generation")
	}
}

func TestRetryGatewaysPublishesIndependentSuccess(t *testing.T) {
	previous := config.Current()
	cfg := *previous
	cfg.Apisix = &config.ApisixConfig{AdminURL: "https://apisix.example.test"}
	cfg.Caddy = &config.CaddyConfig{AdminURL: "https://caddy.example.test"}
	cfg.Notify = &config.NotifyConfig{}
	config.Publish(&cfg)
	t.Cleanup(func() { config.Publish(previous) })
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	for _, healthy := range []string{"apisix", "caddy"} {
		t.Run(healthy, func(t *testing.T) {
			http.DefaultTransport = gatewayProbeTransport(func(r *http.Request) (*http.Response, error) {
				if !strings.HasPrefix(r.URL.Host, healthy+".") {
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
				body := "{}"
				if healthy == "apisix" {
					body = `{"list":[]}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			})
			watcher := notify.NewFaultWatcher(cfg.Notify, notify.FaultSources{}, nil)
			metricService := metrics.NewService(false, nil)
			app := &serviceGeneration{cfg: &cfg, metricsSvc: metricService, faultWatcher: watcher}
			initial := &availableServices{probes: map[string]func(context.Context) bool{}}
			app.availability.Store(initial)
			app.retryGateways(t.Context())
			if len(initial.probes) != 0 || initial.apisixSvc != nil || initial.caddySvc != nil {
				t.Fatal("recovery mutated a previously published snapshot")
			}
			if app.metricsSvc != metricService || app.faultWatcher != watcher {
				t.Fatal("recovery replaced an existing worker")
			}
			if !app.isServiceAvailable(healthy) {
				t.Fatal("successful gateway was discarded by sibling timeout")
			}
			if len(app.availability.Load().probes) != 1 {
				t.Fatal("unavailable sibling was marked ready")
			}
			app.faultWatcher.Stop()
		})
	}
	t.Run("parent cancellation", func(t *testing.T) {
		http.DefaultTransport = gatewayProbeTransport(func(r *http.Request) (*http.Response, error) {
			return nil, r.Context().Err()
		})
		app := &serviceGeneration{cfg: &cfg}
		initial := &availableServices{probes: map[string]func(context.Context) bool{}}
		app.availability.Store(initial)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		app.retryGateways(ctx)
		if app.availability.Load() != initial {
			t.Fatal("cancelled lifecycle published availability")
		}
	})
}
