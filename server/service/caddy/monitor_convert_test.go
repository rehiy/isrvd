package caddy

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func nearMetric(t *testing.T, value *float64, expected float64) {
	t.Helper()
	if value == nil || math.Abs(*value-expected) > 1e-6 {
		t.Fatalf("got %v, want %g", value, expected)
	}
}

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
	m := NewMonitorConverter(60 * time.Second)
	now := time.Unix(1000, 0)
	first, state, err := m.Sample(caddyFixture(0), now)
	if err != nil || state != "warming" || first.Data.RequestsPerSecond != nil {
		t.Fatalf("first sample: %v %s %+v", err, state, first)
	}
	second, _, err := m.Sample(caddyFixture(1), now.Add(10*time.Second))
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
	zero, _, err := m.Sample(caddyFixture(1), now.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	nearMetric(t, zero.Data.RequestsPerSecond, 0)
	if zero.Data.LatencyMs != nil || zero.Data.HTTP5xxPercent != nil {
		t.Fatal("zero requests manufactured latency or an error ratio")
	}
	reset, state, err := m.Sample(caddyFixture(0), now.Add(30*time.Second))
	if err != nil || state != "warming" || reset.Data.RequestsPerSecond != nil || reset.Epoch == second.Epoch {
		t.Fatal("counter reset was not isolated")
	}
	gap, _, err := m.Sample(caddyFixture(1), now.Add(300*time.Second))
	if err != nil || gap.Data.RequestsPerSecond != nil || gap.Epoch == reset.Epoch {
		t.Fatal("sampling gap was not isolated")
	}
}

func TestCaddyMissingTypesAndScope(t *testing.T) {
	m := NewMonitorConverter(60 * time.Second)
	for i := range 2 {
		record, _, err := m.Sample(withoutMetricTypes(caddyFixture(i)), time.Unix(1000+int64(i)*10, 0))
		if err != nil || record == nil {
			t.Fatal(err)
		}
		if i == 1 {
			nearMetric(t, record.Data.RequestsPerSecond, 2)
			nearMetric(t, record.Data.LatencyMs, 100)
			nearMetric(t, record.Data.P95LatencyMs, 460)
		}
	}
	empty, state, err := m.Sample([]byte("caddy_http_requests_total{handler=\"file_server\"} 123\napisix_http_status 20\n"), time.Now())
	if err != nil || state != "no_metrics" || empty != nil {
		t.Fatal("unrelated handler or service metrics were accepted")
	}
	if _, _, err := m.Sample([]byte("caddy_http_requests_total{handler=\"reverse_proxy\"} NaN\n"), time.Now()); err == nil {
		t.Fatal("nonfinite counter accepted")
	}
}

func TestCaddyStatusUsesResponseHistograms(t *testing.T) {
	m := NewMonitorConverter(60 * time.Second)
	for i := range 2 {
		text := strings.ReplaceAll(string(caddyFixture(i)), "caddy_http_requests_total{handler=\"reverse_proxy\",", "caddy_http_requests_total{code=\"500\",handler=\"reverse_proxy\",")
		record, _, err := m.Sample([]byte(text), time.Unix(1000+int64(i)*10, 0))
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			nearMetric(t, record.Data.HTTP5xxPercent, 20)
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

func TestMonitorVersions(t *testing.T) {
	converter := NewMonitorConverter(time.Minute)
	now := time.Now()
	record, state, err := converter.Sample([]byte(`go_build_info{path="github.com/caddyserver/caddy/v2",version="v2.10.2"} 1
`), now)
	if err != nil || state != "partial" || record == nil || len(record.Versions) != 1 || record.Versions[0] != "v2.10.2" {
		t.Fatalf("sample = %+v, %s, %v", record, state, err)
	}
	for _, metric := range []string{
		`go_build_info{path="caddy",version="(devel)"} 1`,
		`go_build_info{path="github.com/example/other",version="v1.0.0"} 1`,
		`go_info{version="go1.25.0"} 1`,
	} {
		record, state, err = converter.Sample([]byte(metric+"\n"), now.Add(time.Second))
		if err != nil || record != nil || state != "no_metrics" {
			t.Fatalf("unknown version sample = %+v, %s, %v", record, state, err)
		}
	}
}
