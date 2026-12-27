package caddy

import (
	"slices"
	"strings"
	"time"

	"isrvd/pkgs/prometheus"
)

type MonitorValues struct {
	RequestsPerSecond     *float64 `json:"requestsPerSecond,omitempty"`
	IngressBytesPerSecond *float64 `json:"ingressBytesPerSecond,omitempty"`
	EgressBytesPerSecond  *float64 `json:"egressBytesPerSecond,omitempty"`
	HTTP5xxPercent        *float64 `json:"http5xxPercent,omitempty"`
	LatencyMs             *float64 `json:"latencyMs,omitempty"`
	P95LatencyMs          *float64 `json:"p95LatencyMs,omitempty"`
	InFlightRequests      *float64 `json:"inFlightRequests,omitempty"`
}

type MonitorRecord struct {
	Ts       int64         `json:"ts"`
	Epoch    string        `json:"epoch"`
	Data     MonitorValues `json:"data"`
	Versions []string      `json:"versions,omitempty"` // 运行版本
}

// MonitorConverter contains only the source metric baseline, never history or scheduling.
type MonitorConverter struct {
	baseline prometheus.Snapshot
	maxGap   time.Duration
}

func NewMonitorConverter(maxGap time.Duration) *MonitorConverter {
	return &MonitorConverter{maxGap: maxGap}
}
func (m *MonitorConverter) Reset() { m.baseline.Reset() }

func (m *MonitorConverter) Sample(text []byte, now time.Time) (*MonitorRecord, string, error) {
	families, err := prometheus.DecodeMetrics(text, map[string]string{
		"go_build_info": "gauge", "process_start_time_seconds": "gauge", "caddy_http_requests_total": "counter", "caddy_http_requests_in_flight": "gauge",
		"caddy_http_request_duration_seconds": "histogram", "caddy_http_request_size_bytes": "histogram", "caddy_http_response_size_bytes": "histogram",
	})
	if err != nil {
		return nil, "parse_failed", err
	}
	series := make(map[string]prometheus.Series)
	var values MonitorValues
	var versions []string
	var process *float64
	for name, family := range families {
		for _, metric := range family.Metric {
			if name == "go_build_info" {
				path := prometheus.Label(metric.Label, "path")
				version := prometheus.Label(metric.Label, "version")
				if (path == "caddy" || path == "github.com/caddyserver/caddy/v2" || path == "github.com/caddyserver/caddy/v2/cmd/caddy") && version != "" && version != "(devel)" && metric.GetGauge().GetValue() == 1 {
					versions = append(versions, version)
				}
				continue
			}
			if name == "process_start_time_seconds" {
				process = prometheus.NonNegativeValue(metric.GetGauge().GetValue())
				continue
			}
			if prometheus.Label(metric.Label, "handler") != "reverse_proxy" {
				continue
			}
			switch name {
			case "caddy_http_requests_total":
				err = prometheus.SeriesAdd(series, name, metric, []float64{metric.GetCounter().GetValue()}, nil)
			case "caddy_http_requests_in_flight":
				prometheus.GaugeAdd(&values.InFlightRequests, metric.GetGauge().GetValue())
			case "caddy_http_request_duration_seconds":
				err = prometheus.HistogramAdd(series, name, metric, 1000, true)
			case "caddy_http_request_size_bytes":
				err = prometheus.HistogramAdd(series, name, metric, 1, false)
			case "caddy_http_response_size_bytes":
				err = prometheus.HistogramAdd(series, name, metric, 1, false)
			}
			if err != nil {
				return nil, "parse_failed", err
			}
		}
	}
	if len(series) == 0 && values.InFlightRequests == nil && len(versions) == 0 {
		return nil, "no_metrics", nil
	}
	deltas, period := m.baseline.Update(series, process, now, m.maxGap)
	if period > 0 {
		var requests, statusRequests, failures, ingress, egress, duration, count float64
		var hasRequests, hasIngress, hasEgress bool
		var bounds []float64
		buckets := make(map[float64]float64)
		compatible := true
		for _, delta := range deltas {
			switch delta.Name {
			case "caddy_http_requests_total":
				requests += delta.Values[0]
				hasRequests = true
			case "caddy_http_request_size_bytes":
				ingress += delta.Values[0]
				hasIngress = true
			case "caddy_http_response_size_bytes":
				egress += delta.Values[0]
				hasEgress = true
			case "caddy_http_request_duration_seconds":
				duration += delta.Values[0]
				count += delta.Values[1]
				if code := prometheus.Label(delta.Labels, "code"); code != "" {
					statusRequests += delta.Values[1]
					if strings.HasPrefix(code, "5") {
						failures += delta.Values[1]
					}
				}
				if bounds == nil {
					bounds = delta.Bounds
				} else if !slices.Equal(bounds, delta.Bounds) {
					compatible = false
				}
				for i, bound := range delta.Bounds {
					buckets[bound] += delta.Values[i+2]
				}
			}
		}
		if hasRequests {
			values.RequestsPerSecond = prometheus.NonNegativeValue(requests / period)
		}
		if hasIngress {
			values.IngressBytesPerSecond = prometheus.NonNegativeValue(ingress / period)
		}
		if hasEgress {
			values.EgressBytesPerSecond = prometheus.NonNegativeValue(egress / period)
		}
		if statusRequests > 0 {
			values.HTTP5xxPercent = prometheus.NonNegativeValue(failures / statusRequests * 100)
		}
		if count > 0 {
			values.LatencyMs = prometheus.NonNegativeValue(duration / count)
			if compatible {
				values.P95LatencyMs = prometheus.Quantile95(bounds, buckets, count)
			}
		}
	}
	state := "ready"
	if values.RequestsPerSecond == nil || values.IngressBytesPerSecond == nil || values.EgressBytesPerSecond == nil || values.LatencyMs == nil || values.HTTP5xxPercent == nil {
		state = "partial"
	}
	if period == 0 && len(series) > 0 {
		state = "warming"
	}
	slices.Sort(versions)
	return &MonitorRecord{Ts: now.Unix(), Epoch: m.baseline.Epoch(), Data: values, Versions: slices.Compact(versions)}, state, nil
}

func (r MonitorRecord) SampleIdentity() (int64, string) { return r.Ts, r.Epoch }
