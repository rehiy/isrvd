package monitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rehiy/libgo/jsonl"

	"isrvd/server/service/apisix"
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
	m := NewApisixMonitor(t.TempDir(), server.URL, 5)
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
		record := apisix.MonitorRecord{Ts: now - 400 + int64(i), Epoch: "old", Data: apisix.MonitorValues{RequestsPerSecond: new(float64(1))}}
		if err := store.Append(storedApisixMonitorRecord{Target: hex.EncodeToString(target[:]), MonitorRecord: record}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	m := NewApisixMonitor(dir, url, 0)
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
	m = NewApisixMonitor(dir, "https://b.example.invalid/metrics", 0)
	defer m.Stop()
	resp, err = m.Inspect(context.Background(), 3600)
	if err != nil || resp.Latest != nil || len(resp.Records) != 0 {
		t.Fatal("history from another target leaked")
	}
}

func waitForRestoredApisix(t *testing.T, m *ApisixMonitor) {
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
