package apisix

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

	"github.com/rehiy/libgo/jsonl"

	"isrvd/server/monitoring"
)

func apisixFixture(n int) []byte {
	return fmt.Appendf(nil, `# TYPE apisix_http_status counter
apisix_http_status{route="r1",code="200"} %d
# TYPE apisix_bandwidth counter
apisix_bandwidth{route="r1",type="ingress"} %d
apisix_bandwidth{route="r1",type="egress"} %d
# TYPE apisix_http_latency histogram
apisix_http_latency_bucket{route="r1",type="request",le="10"} %d
apisix_http_latency_bucket{route="r1",type="request",le="50"} %d
apisix_http_latency_bucket{route="r1",type="request",le="+Inf"} %d
apisix_http_latency_sum{route="r1",type="request"} %d
apisix_http_latency_count{route="r1",type="request"} %d
# TYPE apisix_nginx_http_current_connections gauge
apisix_nginx_http_current_connections{state="active"} 0
# TYPE apisix_etcd_reachable gauge
apisix_etcd_reachable 1
# TYPE apisix_upstream_status gauge
apisix_upstream_status{name="r1",ip="192.0.2.1",port="80"} 1
apisix_upstream_status{name="r1",ip="192.0.2.2",port="80"} 0
`, 100+n*20, 1000+n*2000, 2000+n*3000, 90+n*18, 100+n*20, 100+n*20, 1000+n*200, 100+n*20)
}

func TestApisixStatistics(t *testing.T) {
	m := NewMonitor("", "", 15)
	now := time.Unix(1000, 0)
	first, state, err := m.sample(apisixFixture(0), now)
	if err != nil || state != "warming" || first.Data.RequestsPerSecond != nil {
		t.Fatalf("first sample: %v %s %+v", err, state, first)
	}
	second, _, err := m.sample(apisixFixture(1), now.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	nearMetric(t, second.Data.RequestsPerSecond, 2)
	nearMetric(t, second.Data.IngressBytesPerSecond, 200)
	nearMetric(t, second.Data.EgressBytesPerSecond, 300)
	nearMetric(t, second.Data.LatencyMs, 10)
	nearMetric(t, second.Data.P95LatencyMs, 30)
	nearMetric(t, second.Data.HTTP5xxPercent, 0)
	nearMetric(t, second.Data.ActiveConnections, 0)
	nearMetric(t, second.Data.HealthyUpstreams, 1)
	nearMetric(t, second.Data.UnhealthyUpstreams, 1)
	if second.Epoch != first.Epoch {
		t.Fatal("continuous samples changed epoch")
	}
	zero, _, err := m.sample(apisixFixture(1), now.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	nearMetric(t, zero.Data.RequestsPerSecond, 0)
	if zero.Data.LatencyMs != nil || zero.Data.HTTP5xxPercent != nil {
		t.Fatal("zero requests manufactured latency or an error ratio")
	}
	reset, state, err := m.sample(apisixFixture(0), now.Add(30*time.Second))
	if err != nil || state != "warming" || reset.Data.RequestsPerSecond != nil || reset.Epoch == second.Epoch {
		t.Fatal("counter reset was not isolated")
	}
	gap, _, err := m.sample(apisixFixture(1), now.Add(300*time.Second))
	if err != nil || gap.Data.RequestsPerSecond != nil || gap.Epoch == reset.Epoch {
		t.Fatal("sampling gap was not isolated")
	}
	changed := strings.ReplaceAll(string(apisixFixture(2)), "r1", "r2")
	label, _, err := m.sample([]byte(changed), now.Add(310*time.Second))
	if err != nil || label.Data.RequestsPerSecond != nil || label.Epoch == gap.Epoch {
		t.Fatal("label changes created traffic")
	}
}

func TestApisixMissingTypesAndBoundaries(t *testing.T) {
	m := NewMonitor("", "", 15)
	for i := range 2 {
		record, _, err := m.sample(withoutMetricTypes(apisixFixture(i)), time.Unix(1000+int64(i)*10, 0))
		if err != nil || record == nil {
			t.Fatal(err)
		}
		if i == 1 {
			nearMetric(t, record.Data.RequestsPerSecond, 2)
			nearMetric(t, record.Data.LatencyMs, 10)
			nearMetric(t, record.Data.P95LatencyMs, 30)
		}
	}
	for _, text := range []string{
		"apisix_http_status NaN\n", "apisix_http_status +Inf\n",
		"# TYPE apisix_http_status gauge\napisix_http_status 12\n",
		"apisix_http_status{code=\"200\"} 1\napisix_http_status{code=\"200\"} 2\n",
		"apisix_http_status{route=\"secret-token\" broken\n",
		strings.Repeat("apisix_http_status 1\n", monitoring.MaxMetricSamples+1),
	} {
		if _, _, err := m.sample([]byte(text), time.Now()); err == nil || strings.Contains(err.Error(), "secret-token") {
			t.Fatal("malformed exposition accepted or content leaked")
		}
	}
	empty, state, err := m.sample([]byte("caddy_http_requests_total 123\n"), time.Now())
	if err != nil || state != "no_metrics" || empty != nil {
		t.Fatal("unrelated service metrics were accepted")
	}
}

func TestApisixStatusUsesRequestCounters(t *testing.T) {
	m := NewMonitor("", "", 15)
	for i := range 2 {
		text := strings.ReplaceAll(string(apisixFixture(i)), "type=\"request\"", "type=\"request\",code=\"500\"")
		record, _, err := m.sample([]byte(text), time.Unix(1000+int64(i)*10, 0))
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			nearMetric(t, record.Data.HTTP5xxPercent, 0)
		}
	}
}

func TestApisixCollectionFailures(t *testing.T) {
	var calls, mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch mode.Load() {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			_, _ = w.Write([]byte("unrelated 1\n"))
		case 3:
			_, _ = w.Write([]byte("apisix_http_status{private=\"secret\" invalid\n"))
		default:
			_, _ = w.Write(apisixFixture(int(n)))
		}
	}))
	defer server.Close()
	m := NewMonitor(t.TempDir(), server.URL, 5)
	defer m.Stop()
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
	for _, check := range []struct {
		mode  int32
		state string
	}{{1, "fetch_failed"}, {2, "no_metrics"}, {3, "parse_failed"}} {
		mode.Store(check.mode)
		m.Collect(context.Background())
		resp, err := m.Inspect(context.Background(), 0)
		if err != nil || resp.State != check.state || resp.Latest != first {
			t.Fatalf("failure replaced latest: %+v %v", resp, err)
		}
	}
	mode.Store(0)
	m.Collect(context.Background())
	recovered, err := m.Inspect(t.Context(), 0)
	if err != nil || recovered.State != "warming" || recovered.Latest.Epoch == first.Epoch || recovered.Latest.Data.RequestsPerSecond != nil {
		t.Fatal("recovery crossed the failed interval")
	}
}

func TestApisixHistoryIsolation(t *testing.T) {
	dir := t.TempDir()
	const url = "https://a.example.invalid/metrics"
	// Seed a file using the existing target hash and flat JSONL format.
	target := sha256.Sum256([]byte("apisix\x00" + url))
	store, err := jsonl.New(dir, jsonl.Naming{Prefix: "apisix", Sep: "_", Suffix: ".jsonl"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	for i := range 400 {
		record := MonitorRecord{Ts: now - 400 + int64(i), Epoch: "old", Data: MonitorValues{RequestsPerSecond: new(float64(1))}}
		if err := store.Append(storedMonitorRecord{Target: hex.EncodeToString(target[:]), MonitorRecord: record}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	m := NewMonitor(dir, url, 0)
	old := filepath.Join(dir, "apisix_"+time.Now().AddDate(0, 0, -10).Format("2006-01-02")+".jsonl")
	if err := os.WriteFile(old, []byte("\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m.Start(t.Context())
	waitForRestoredApisix(t, m)
	for deadline := time.Now().Add(time.Second); ; {
		_, err := os.Stat(old)
		if os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expired gateway file was not removed: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	resp, err := m.Inspect(context.Background(), 3600)
	if err != nil || resp.Latest == nil || resp.State != "disabled" || !resp.Stale || len(resp.Records) == 0 || len(resp.Records) > 301 {
		t.Fatalf("disabled history not queryable: %+v %v", resp, err)
	}
	seen := make(map[int64]bool)
	for _, record := range resp.Records {
		bucket := record.Ts / resp.BucketSeconds
		if seen[bucket] {
			t.Fatal("history contains duplicate Unix-aligned buckets")
		}
		seen[bucket] = true
	}
	latestBucket := resp.Latest.Ts / resp.BucketSeconds
	if !seen[latestBucket] {
		t.Fatal("latest sample missing from its history bucket")
	}
	m.Stop()
	m.Stop()
	m = NewMonitor(dir, "https://b.example.invalid/metrics", 0)
	defer m.Stop()
	resp, err = m.Inspect(context.Background(), 3600)
	if err != nil || resp.Latest != nil || len(resp.Records) != 0 {
		t.Fatal("history from another target leaked")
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

func waitForRestoredApisix(t *testing.T, m *Monitor) {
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
