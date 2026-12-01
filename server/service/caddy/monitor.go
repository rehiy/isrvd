package caddy

import (
	"context"
	"slices"
	"strings"
	"time"

	"isrvd/pkgs/prometheus"
	"isrvd/server/internal/monitoring"
)

const monitorPrefix = "caddy"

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
	Ts    int64         `json:"ts"`
	Epoch string        `json:"epoch"`
	Data  MonitorValues `json:"data"`
}

type MonitorResult struct {
	Configured    bool            `json:"configured"`
	Interval      int             `json:"interval"`
	State         string          `json:"state"`
	StorageState  string          `json:"storageState"`
	LastAttemptAt int64           `json:"lastAttemptAt"`
	Stale         bool            `json:"stale"`
	Latest        *MonitorRecord  `json:"latest,omitempty"`
	Records       []MonitorRecord `json:"records"`
	From          int64           `json:"from"`
	To            int64           `json:"to"`
	BucketSeconds int64           `json:"bucketSeconds"`
}

type storedMonitorRecord struct {
	Target string `json:"target"`
	MonitorRecord
}

// Monitor 独立管理本服务的指标采样，与管理 API 的连接状态无关。
type Monitor struct {
	*monitoring.GatewaySampler[MonitorRecord]
	baseline prometheus.Snapshot
	interval int
}

func NewMonitor(dir, url string, interval int) *Monitor {
	m := &Monitor{interval: interval}
	m.GatewaySampler = monitoring.NewGatewaySampler(dir, monitorPrefix, url, interval, m.sample, m.baseline.Reset,
		func(target string, record MonitorRecord) any {
			return storedMonitorRecord{Target: target, MonitorRecord: record}
		})
	return m
}

func (r MonitorRecord) SampleIdentity() (int64, string) {
	return r.Ts, r.Epoch
}

// sample selects one handler scope and normalizes Caddy durations to milliseconds.
func (m *Monitor) sample(text []byte, now time.Time) (*MonitorRecord, string, error) {
	families, err := prometheus.DecodeMetrics(text, map[string]string{
		"process_start_time_seconds": "gauge", "caddy_http_requests_total": "counter", "caddy_http_requests_in_flight": "gauge",
		"caddy_http_request_duration_seconds": "histogram", "caddy_http_request_size_bytes": "histogram", "caddy_http_response_size_bytes": "histogram",
	})
	if err != nil {
		return nil, "parse_failed", err
	}
	series := make(map[string]prometheus.Series)
	var values MonitorValues
	var process *float64
	for name, family := range families {
		for _, metric := range family.Metric {
			if name == "process_start_time_seconds" {
				process = prometheus.FiniteValue(metric.GetGauge().GetValue())
				continue
			}
			if prometheus.Label(metric.Label, "handler") != "reverse_proxy" {
				continue
			}
			switch name {
			case "caddy_http_requests_total":
				err = prometheus.AddSeries(series, name, metric, []float64{metric.GetCounter().GetValue()}, nil)
			case "caddy_http_requests_in_flight":
				prometheus.AddGauge(&values.InFlightRequests, metric.GetGauge().GetValue())
			case "caddy_http_request_duration_seconds":
				err = prometheus.AddHistogram(series, name, metric, 1000, true)
			case "caddy_http_request_size_bytes":
				err = prometheus.AddHistogram(series, name, metric, 1, false)
			case "caddy_http_response_size_bytes":
				err = prometheus.AddHistogram(series, name, metric, 1, false)
			}
			if err != nil {
				return nil, "parse_failed", err
			}
		}
	}
	if len(series) == 0 && values.InFlightRequests == nil {
		return nil, "no_metrics", nil
	}
	deltas, period := m.baseline.Update(series, process, now, time.Duration(max(monitoring.SampleMaxAge(m.interval), 60))*time.Second)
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
			values.RequestsPerSecond = prometheus.FiniteValue(requests / period)
		}
		if hasIngress {
			values.IngressBytesPerSecond = prometheus.FiniteValue(ingress / period)
		}
		if hasEgress {
			values.EgressBytesPerSecond = prometheus.FiniteValue(egress / period)
		}
		if statusRequests > 0 {
			values.HTTP5xxPercent = prometheus.FiniteValue(failures / statusRequests * 100)
		}
		if count > 0 {
			values.LatencyMs = prometheus.FiniteValue(duration / count)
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
	return &MonitorRecord{Ts: now.Unix(), Epoch: m.baseline.Epoch(), Data: values}, state, nil
}

// Inspect 读取 Caddy 最新样本或历史。
func (m *Monitor) Inspect(ctx context.Context, since int64) (*MonitorResult, error) {
	if m == nil {
		return nil, monitoring.ErrUnavailable
	}
	result, err := m.Result(ctx, since)
	return (*MonitorResult)(result), err
}
