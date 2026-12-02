package apisix

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"isrvd/pkgs/prometheus"
)

func nearMetric(t *testing.T, value *float64, expected float64) {
	t.Helper()
	if value == nil || math.Abs(*value-expected) > 1e-6 {
		t.Fatalf("got %v, want %g", value, expected)
	}
}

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
	m := NewMonitorConverter(60 * time.Second)
	now := time.Unix(1000, 0)
	first, state, err := m.Sample(apisixFixture(0), now)
	if err != nil || state != "warming" || first.Data.RequestsPerSecond != nil {
		t.Fatalf("first sample: %v %s %+v", err, state, first)
	}
	second, _, err := m.Sample(apisixFixture(1), now.Add(10*time.Second))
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
	zero, _, err := m.Sample(apisixFixture(1), now.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	nearMetric(t, zero.Data.RequestsPerSecond, 0)
	if zero.Data.LatencyMs != nil || zero.Data.HTTP5xxPercent != nil {
		t.Fatal("zero requests manufactured latency or an error ratio")
	}
	reset, state, err := m.Sample(apisixFixture(0), now.Add(30*time.Second))
	if err != nil || state != "warming" || reset.Data.RequestsPerSecond != nil || reset.Epoch == second.Epoch {
		t.Fatal("counter reset was not isolated")
	}
	gap, _, err := m.Sample(apisixFixture(1), now.Add(300*time.Second))
	if err != nil || gap.Data.RequestsPerSecond != nil || gap.Epoch == reset.Epoch {
		t.Fatal("sampling gap was not isolated")
	}
	changed := strings.ReplaceAll(string(apisixFixture(2)), "r1", "r2")
	label, _, err := m.Sample([]byte(changed), now.Add(310*time.Second))
	if err != nil || label.Data.RequestsPerSecond != nil || label.Epoch == gap.Epoch {
		t.Fatal("label changes created traffic")
	}
}

func TestApisixMissingTypesAndBoundaries(t *testing.T) {
	m := NewMonitorConverter(60 * time.Second)
	for i := range 2 {
		record, _, err := m.Sample(withoutMetricTypes(apisixFixture(i)), time.Unix(1000+int64(i)*10, 0))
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
		strings.Repeat("apisix_http_status 1\n", prometheus.MaxMetricSamples+1),
	} {
		if _, _, err := m.Sample([]byte(text), time.Now()); err == nil || strings.Contains(err.Error(), "secret-token") {
			t.Fatal("malformed exposition accepted or content leaked")
		}
	}
	empty, state, err := m.Sample([]byte("caddy_http_requests_total 123\n"), time.Now())
	if err != nil || state != "no_metrics" || empty != nil {
		t.Fatal("unrelated service metrics were accepted")
	}
}

func TestApisixStatusUsesRequestCounters(t *testing.T) {
	m := NewMonitorConverter(60 * time.Second)
	for i := range 2 {
		text := strings.ReplaceAll(string(apisixFixture(i)), "type=\"request\"", "type=\"request\",code=\"500\"")
		record, _, err := m.Sample([]byte(text), time.Unix(1000+int64(i)*10, 0))
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			nearMetric(t, record.Data.HTTP5xxPercent, 0)
		}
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
