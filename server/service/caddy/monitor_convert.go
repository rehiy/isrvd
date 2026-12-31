package caddy

import (
	"strings"
	"time"

	"isrvd/pkgs/prometheus"
)

// MonitorValues 是一次采样得出的 Caddy 指标，无法计算的项为 nil。
type MonitorValues struct {
	RequestsPerSecond     *float64 `json:"requestsPerSecond,omitempty"`
	IngressBytesPerSecond *float64 `json:"ingressBytesPerSecond,omitempty"`
	EgressBytesPerSecond  *float64 `json:"egressBytesPerSecond,omitempty"`
	HTTP5xxPercent        *float64 `json:"http5xxPercent,omitempty"`
	LatencyMs             *float64 `json:"latencyMs,omitempty"`
	P95LatencyMs          *float64 `json:"p95LatencyMs,omitempty"`
	InFlightRequests      *float64 `json:"inFlightRequests,omitempty"`
}

// MonitorRecord 是一条 Caddy 监控历史记录。
type MonitorRecord struct {
	Ts    int64         `json:"ts"`
	Epoch string        `json:"epoch"`
	Data  MonitorValues `json:"data"`
}

// MonitorConverter 仅保存源指标基线，不涉及历史记录和调度。
type MonitorConverter struct {
	baseline prometheus.Snapshot
	maxGap   time.Duration
}

// NewMonitorConverter 创建转换器，并指定允许的最大采集间隔。
func NewMonitorConverter(maxGap time.Duration) *MonitorConverter {
	return &MonitorConverter{maxGap: maxGap}
}

// Reset 清除指标基线。
func (m *MonitorConverter) Reset() { m.baseline.Reset() }

// Sample 将一次 Prometheus 文本采集转换为监控记录和状态标签。
func (m *MonitorConverter) Sample(text []byte, now time.Time) (*MonitorRecord, string, error) {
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
	if len(series) == 0 && values.InFlightRequests == nil {
		return nil, "no_metrics", nil
	}
	deltas, period := m.baseline.Update(series, process, now, m.maxGap)
	if period > 0 {
		var requests, statusRequests, failures, ingress, egress float64
		var hasRequests, hasIngress, hasEgress bool
		var latency prometheus.HistogramSum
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
				latency.Add(delta)
				if code := prometheus.Label(delta.Labels, "code"); code != "" {
					statusRequests += delta.Values[1]
					if strings.HasPrefix(code, "5") {
						failures += delta.Values[1]
					}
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
		values.LatencyMs, values.P95LatencyMs = latency.Summary()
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

// SampleIdentity 返回用于标识采样序列的时间戳和基线纪元。
func (r MonitorRecord) SampleIdentity() (int64, string) { return r.Ts, r.Epoch }
