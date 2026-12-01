package caddy

import (
	"context"
	"fmt"
	"math"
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

func TestCaddyStatistics(t *testing.T) {
	m := NewMonitor("", "", 15)
	now := time.Unix(1000, 0)
	first, state, err := m.sample(caddyFixture(0), now)
	if err != nil || state != "warming" || first.Data.RequestsPerSecond != nil {
		t.Fatalf("first sample: %v %s %+v", err, state, first)
	}
	second, _, err := m.sample(caddyFixture(1), now.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	nearMetric(t, second.Data.RequestsPerSecond, 2)
	nearMetric(t, second.Data.IngressBytesPerSecond, 200)
	nearMetric(t, second.Data.EgressBytesPerSecond, 200)
	nearMetric(t, second.Data.LatencyMs, 100)
	nearMetric(t, second.Data.P95LatencyMs, 460)
	nearMetric(t, second.Data.HTTP5xxPercent, 20)
	nearMetric(t, second.Data.InFlightRequests, 3)
	if second.Epoch != first.Epoch {
		t.Fatal("continuous samples changed epoch")
	}
	zero, _, err := m.sample(caddyFixture(1), now.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	nearMetric(t, zero.Data.RequestsPerSecond, 0)
	if zero.Data.LatencyMs != nil || zero.Data.HTTP5xxPercent != nil {
		t.Fatal("zero requests manufactured latency or an error ratio")
	}
	reset, state, err := m.sample(caddyFixture(0), now.Add(30*time.Second))
	if err != nil || state != "warming" || reset.Data.RequestsPerSecond != nil || reset.Epoch == second.Epoch {
		t.Fatal("counter reset was not isolated")
	}
	gap, _, err := m.sample(caddyFixture(1), now.Add(300*time.Second))
	if err != nil || gap.Data.RequestsPerSecond != nil || gap.Epoch == reset.Epoch {
		t.Fatal("sampling gap was not isolated")
	}
}

func TestCaddyMissingTypesAndScope(t *testing.T) {
	m := NewMonitor("", "", 15)
	for i := range 2 {
		record, _, err := m.sample(withoutMetricTypes(caddyFixture(i)), time.Unix(1000+int64(i)*10, 0))
		if err != nil || record == nil {
			t.Fatal(err)
		}
		if i == 1 {
			nearMetric(t, record.Data.RequestsPerSecond, 2)
			nearMetric(t, record.Data.LatencyMs, 100)
			nearMetric(t, record.Data.P95LatencyMs, 460)
		}
	}
	empty, state, err := m.sample([]byte("caddy_http_requests_total{handler=\"file_server\"} 123\napisix_http_status 20\n"), time.Now())
	if err != nil || state != "no_metrics" || empty != nil {
		t.Fatal("unrelated handler or service metrics were accepted")
	}
	if _, _, err := m.sample([]byte("caddy_http_requests_total{handler=\"reverse_proxy\"} NaN\n"), time.Now()); err == nil {
		t.Fatal("nonfinite counter accepted")
	}
}

func TestCaddyStatusUsesResponseHistograms(t *testing.T) {
	m := NewMonitor("", "", 15)
	for i := range 2 {
		text := strings.ReplaceAll(string(caddyFixture(i)), "caddy_http_requests_total{handler=\"reverse_proxy\",", "caddy_http_requests_total{code=\"500\",handler=\"reverse_proxy\",")
		record, _, err := m.sample([]byte(text), time.Unix(1000+int64(i)*10, 0))
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			nearMetric(t, record.Data.HTTP5xxPercent, 20)
		}
	}
}

func TestCaddyHistoryReadRecovers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "caddy_"+time.Now().Format("2006-01-02")+".jsonl")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	m := NewMonitor(dir, "https://caddy.example.invalid/metrics", 0)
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
	m := NewMonitor(dir, server.URL, 5)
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
	m = NewMonitor(dir, server.URL, 0)
	m.Start(t.Context())
	waitForRestoredCaddy(t, m)
	resp, err = m.Inspect(context.Background(), 3600)
	if err != nil || resp.Latest == nil || len(resp.Records) == 0 || resp.State != "disabled" {
		t.Fatalf("Caddy history unavailable: %+v %v", resp, err)
	}
	m.Stop()
	m = NewMonitor(dir, "https://other.example.invalid/metrics", 0)
	defer m.Stop()
	resp, err = m.Inspect(context.Background(), 3600)
	if err != nil || resp.Latest != nil || len(resp.Records) != 0 {
		t.Fatal("history from another Caddy target leaked")
	}
}

func nearMetric(t *testing.T, value *float64, expected float64) {
	t.Helper()
	if value == nil || math.Abs(*value-expected) > 1e-6 {
		t.Fatalf("got %v, want %g", value, expected)
	}
}

func withoutMetricTypes(text []byte) []byte {
	var lines []string
	for _, line := range strings.Split(string(text), "\n") {
		if !strings.HasPrefix(line, "# TYPE") {
			lines = append(lines, line)
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

func waitForRestoredCaddy(t *testing.T, m *Monitor) {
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
