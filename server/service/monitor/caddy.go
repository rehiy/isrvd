package monitor

import (
	"context"
	"slices"
	"strings"
	"time"
)

const CaddyPrefix = "caddy"

type CaddyValues struct {
	RequestsPerSecond     *float64 `json:"requestsPerSecond,omitempty"`
	IngressBytesPerSecond *float64 `json:"ingressBytesPerSecond,omitempty"`
	EgressBytesPerSecond  *float64 `json:"egressBytesPerSecond,omitempty"`
	HTTP5xxPercent        *float64 `json:"http5xxPercent,omitempty"`
	LatencyMs             *float64 `json:"latencyMs,omitempty"`
	P95LatencyMs          *float64 `json:"p95LatencyMs,omitempty"`
	InFlightRequests      *float64 `json:"inFlightRequests,omitempty"`
}

type CaddyRecord struct {
	Ts    int64       `json:"ts"`
	Epoch string      `json:"epoch"`
	Data  CaddyValues `json:"data"`
}

type CaddyMonitorResult struct {
	Configured    bool          `json:"configured"`
	Interval      int           `json:"interval"`
	State         string        `json:"state"`
	StorageState  string        `json:"storageState"`
	LastAttemptAt int64         `json:"lastAttemptAt"`
	Stale         bool          `json:"stale"`
	Latest        *CaddyRecord  `json:"latest,omitempty"`
	Records       []CaddyRecord `json:"records"`
	From          int64         `json:"from"`
	To            int64         `json:"to"`
	BucketSeconds int64         `json:"bucketSeconds"`
}

type storedCaddyRecord struct {
	Target string `json:"target"`
	CaddyRecord
}

type caddyMonitor struct {
	*gatewayMonitor[CaddyRecord]
}

func newCaddyMonitor(dir, url string, interval int) *caddyMonitor {
	return &caddyMonitor{newGatewayMonitor[CaddyRecord](dir, CaddyPrefix, url, interval)}
}

func (r CaddyRecord) sampleIdentity() (int64, string) {
	return r.Ts, r.Epoch
}

func (m *caddyMonitor) collect(ctx context.Context) {
	m.gatewayMonitor.collect(ctx, m.sample, func(record CaddyRecord) any {
		return storedCaddyRecord{Target: m.target, CaddyRecord: record}
	})
}

// sample selects one handler scope and normalizes Caddy durations to milliseconds.
func (m *caddyMonitor) sample(text []byte, now time.Time) (*CaddyRecord, string, error) {
	families, err := decodeMetrics(text, map[string]string{
		"process_start_time_seconds": "gauge", "caddy_http_requests_total": "counter", "caddy_http_requests_in_flight": "gauge",
		"caddy_http_request_duration_seconds": "histogram", "caddy_http_request_size_bytes": "histogram", "caddy_http_response_size_bytes": "histogram",
	})
	if err != nil {
		return nil, "parse_failed", err
	}
	series := make(map[string]metricSeries)
	var values CaddyValues
	var process *float64
	for name, family := range families {
		for _, metric := range family.Metric {
			if name == "process_start_time_seconds" {
				process = finiteMetricValue(metric.GetGauge().GetValue())
				continue
			}
			if metricLabel(metric.Label, "handler") != "reverse_proxy" {
				continue
			}
			switch name {
			case "caddy_http_requests_total":
				err = addMetricSeries(series, name, metric, []float64{metric.GetCounter().GetValue()}, nil)
			case "caddy_http_requests_in_flight":
				addMetricGauge(&values.InFlightRequests, metric.GetGauge().GetValue())
			case "caddy_http_request_duration_seconds":
				err = addHistogram(series, name, metric, 1000, true)
			case "caddy_http_request_size_bytes":
				err = addHistogram(series, name, metric, 1, false)
			case "caddy_http_response_size_bytes":
				err = addHistogram(series, name, metric, 1, false)
			}
			if err != nil {
				return nil, "parse_failed", err
			}
		}
	}
	if len(series) == 0 && values.InFlightRequests == nil {
		return nil, "no_metrics", nil
	}
	deltas, period := m.baseline.update(series, process, now, m.interval)
	if period > 0 {
		var requests, statusRequests, failures, ingress, egress, duration, count float64
		var hasRequests, hasIngress, hasEgress bool
		var bounds []float64
		buckets := make(map[float64]float64)
		compatible := true
		for _, delta := range deltas {
			switch delta.name {
			case "caddy_http_requests_total":
				requests += delta.values[0]
				hasRequests = true
			case "caddy_http_request_size_bytes":
				ingress += delta.values[0]
				hasIngress = true
			case "caddy_http_response_size_bytes":
				egress += delta.values[0]
				hasEgress = true
			case "caddy_http_request_duration_seconds":
				duration += delta.values[0]
				count += delta.values[1]
				if code := metricLabel(delta.labels, "code"); code != "" {
					statusRequests += delta.values[1]
					if strings.HasPrefix(code, "5") {
						failures += delta.values[1]
					}
				}
				if bounds == nil {
					bounds = delta.bounds
				} else if !slices.Equal(bounds, delta.bounds) {
					compatible = false
				}
				for i, bound := range delta.bounds {
					buckets[bound] += delta.values[i+2]
				}
			}
		}
		if hasRequests {
			values.RequestsPerSecond = finiteMetricValue(requests / period)
		}
		if hasIngress {
			values.IngressBytesPerSecond = finiteMetricValue(ingress / period)
		}
		if hasEgress {
			values.EgressBytesPerSecond = finiteMetricValue(egress / period)
		}
		if statusRequests > 0 {
			values.HTTP5xxPercent = finiteMetricValue(failures / statusRequests * 100)
		}
		if count > 0 {
			values.LatencyMs = finiteMetricValue(duration / count)
			if compatible {
				values.P95LatencyMs = metricQuantile(bounds, buckets, count)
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
	return &CaddyRecord{Ts: now.Unix(), Epoch: m.baseline.epoch, Data: values}, state, nil
}

// CaddyMonitor reads Caddy cache and its own history independently of its Admin API.
func (c *Collector) CaddyMonitor(ctx context.Context, since int64) (*CaddyMonitorResult, error) {
	if c == nil || c.caddy == nil {
		return nil, ErrMonitorUnavailable
	}
	result, err := c.caddy.result(ctx, since)
	return (*CaddyMonitorResult)(result), err
}
