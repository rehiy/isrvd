package monitor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func caddyFixture(n int) []byte {
	var out strings.Builder
	fmt.Fprintf(&out, `# TYPE caddy_http_requests_total counter
caddy_http_requests_total{handler="reverse_proxy",server="srv0"} %d
caddy_http_requests_total{handler="static_response",server="srv0"} %d
# TYPE caddy_http_requests_in_flight gauge
caddy_http_requests_in_flight{handler="reverse_proxy",server="srv0"} 3
caddy_http_requests_in_flight{handler="headers",server="srv0"} 300
# TYPE caddy_http_request_duration_seconds histogram
`, 100+n*20, 900+n*900)
	for _, status := range []struct {
		code         string
		count, delta int
	}{{"200", 80, 16}, {"500", 20, 4}} {
		count := status.count + n*status.delta
		fmt.Fprintf(&out, `caddy_http_request_duration_seconds_bucket{handler="reverse_proxy",server="srv0",code="%s",le="0.1"} %d
caddy_http_request_duration_seconds_bucket{handler="reverse_proxy",server="srv0",code="%s",le="0.5"} %d
caddy_http_request_duration_seconds_bucket{handler="reverse_proxy",server="srv0",code="%s",le="+Inf"} %d
caddy_http_request_duration_seconds_sum{handler="reverse_proxy",server="srv0",code="%s"} %g
caddy_http_request_duration_seconds_count{handler="reverse_proxy",server="srv0",code="%s"} %d
`, status.code, count/2, status.code, count, status.code, count, status.code, float64(status.count)+float64(n*status.delta)/10, status.code, count)
	}
	for _, family := range []string{"caddy_http_request_size_bytes", "caddy_http_response_size_bytes"} {
		fmt.Fprintf(&out, "# TYPE %s histogram\n%s_sum{handler=\"reverse_proxy\",server=\"srv0\",code=\"200\"} %d\n%s_count{handler=\"reverse_proxy\",server=\"srv0\",code=\"200\"} %d\n", family, family, 1000+n*2000, family, 100+n*20)
	}
	return []byte(out.String())
}

func TestCaddyHistoryReadRecovers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "caddy_"+time.Now().Format("2006-01-02")+".jsonl")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	m := NewCaddyMonitor(dir, "https://caddy.example.invalid/metrics", 0)
	defer m.Stop()
	if _, err := m.Inspect(context.Background(), 3600); err == nil {
		t.Fatal("current history read error was hidden")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("\n"), 0600); err != nil {
		t.Fatal(err)
	}
	resp, err := m.Inspect(context.Background(), 3600)
	if err != nil || resp.State != "disabled" || resp.StorageState != "ready" {
		t.Fatalf("startup restore error poisoned subsequent queries: %v", err)
	}
}

func TestCaddyCollectionAndHistory(t *testing.T) {
	var calls atomic.Int32
	var failed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if failed.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(caddyFixture(int(n)))
	}))
	defer server.Close()
	dir := t.TempDir()
	m := NewCaddyMonitor(dir, server.URL, 5)
	m.Collect(context.Background())
	firstResponse, err := m.Inspect(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	first := firstResponse.Latest
	for range 20 {
		if _, err := m.Inspect(context.Background(), 0); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("queries performed extra scrapes")
	}
	failed.Store(true)
	m.Collect(context.Background())
	resp, err := m.Inspect(context.Background(), 0)
	if err != nil || resp.State != "fetch_failed" || resp.Latest != first {
		t.Fatal("failed scrape replaced successful sample")
	}
	failed.Store(false)
	m.Collect(context.Background())
	recovered, err := m.Inspect(t.Context(), 0)
	if err != nil || recovered.State != "warming" || recovered.Latest.Epoch == first.Epoch || recovered.Latest.Data.RequestsPerSecond != nil {
		t.Fatal("recovery crossed the failed interval")
	}
	m.Stop()
	m = NewCaddyMonitor(dir, server.URL, 0)
	m.Start(t.Context())
	waitForRestoredCaddy(t, m)
	resp, err = m.Inspect(context.Background(), 3600)
	if err != nil || resp.Latest == nil || len(resp.Records) == 0 || resp.State != "disabled" {
		t.Fatalf("Caddy history unavailable: %+v %v", resp, err)
	}
	m.Stop()
	m = NewCaddyMonitor(dir, "https://other.example.invalid/metrics", 0)
	defer m.Stop()
	resp, err = m.Inspect(context.Background(), 3600)
	if err != nil || resp.Latest != nil || len(resp.Records) != 0 {
		t.Fatal("history from another Caddy target leaked")
	}
}

func waitForRestoredCaddy(t *testing.T, m *CaddyMonitor) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		response, err := m.Inspect(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if response.Latest != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("history was not restored")
}
