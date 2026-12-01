package monitoring_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"isrvd/server/service/apisix"
	"isrvd/server/service/caddy"
)

func TestGatewayMonitorsStopAndReadHistoryIndependently(t *testing.T) {
	apisixStarted, apisixCancelled := make(chan struct{}), make(chan struct{})
	var apisixCalls atomic.Int32
	apisixServer := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if apisixCalls.Add(1) == 1 {
			close(apisixStarted)
			<-r.Context().Done()
			close(apisixCancelled)
		}
	}))
	defer apisixServer.Close()
	caddyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("caddy_http_requests_in_flight{handler=\"reverse_proxy\"} 3\n"))
	}))
	defer caddyServer.Close()

	dir := t.TempDir()
	a := apisix.NewMonitor(dir, apisixServer.URL, 15)
	b := caddy.NewMonitor(dir, caddyServer.URL, 15)
	defer a.Stop()
	defer b.Stop()
	a.Start(t.Context())
	b.Start(t.Context())

	select {
	case <-apisixStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("APISIX scrape did not start")
	}
	for deadline := time.Now().Add(time.Second); ; {
		result, err := b.Inspect(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if result.Latest != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("blocked APISIX scrape prevented Caddy sampling")
		}
		time.Sleep(5 * time.Millisecond)
	}

	a.Stop()
	select {
	case <-apisixCancelled:
	case <-time.After(time.Second):
		t.Fatal("stopping APISIX did not cancel its scrape")
	}
	a.Collect(t.Context())
	if apisixCalls.Load() != 1 {
		t.Fatal("stopped APISIX collector fetched again")
	}
	b.Collect(t.Context())
	result, err := b.Inspect(t.Context(), 60)
	if err != nil || result.Latest == nil || result.Latest.Data.InFlightRequests == nil ||
		*result.Latest.Data.InFlightRequests != 3 || result.StorageState != "ready" || len(result.Records) == 0 {
		t.Fatalf("Caddy was affected by stopping APISIX: %+v (%v)", result, err)
	}
}
