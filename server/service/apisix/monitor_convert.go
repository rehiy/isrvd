package apisix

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
	ActiveConnections     *float64 `json:"activeConnections,omitempty"`
	EtcdReachable         *float64 `json:"etcdReachable,omitempty"`
	HealthyUpstreams      *float64 `json:"healthyUpstreams,omitempty"`
	UnhealthyUpstreams    *float64 `json:"unhealthyUpstreams,omitempty"`
}

type MonitorRecord struct {
	Ts    int64         `json:"ts"`
	Epoch string        `json:"epoch"`
	Data  MonitorValues `json:"data"`
}

// MonitorConverter contains only the source metric baseline, never history or scheduling.
type MonitorConverter struct {
	baseline prometheus.Snapshot
	maxGap   time.Duration
}

// NewMonitorConverter creates a converter with the maximum allowed scrape gap.
func NewMonitorConverter(maxGap time.Duration) *MonitorConverter {
	return &MonitorConverter{maxGap: maxGap}
}

// Reset clears the metric baseline.
func (m *MonitorConverter) Reset() { m.baseline.Reset() }

// Sample converts one Prometheus text scrape into a monitor record and state label.
func (m *MonitorConverter) Sample(text []byte, now time.Time) (*MonitorRecord, string, error) {
	families, err := prometheus.DecodeMetrics(text, map[string]string{
		"process_start_time_seconds": "gauge", "apisix_http_status": "counter", "apisix_bandwidth": "counter",
		"apisix_http_latency": "histogram", "apisix_nginx_http_current_connections": "gauge",
		"apisix_etcd_reachable": "gauge", "apisix_upstream_status": "gauge",
	})
	if err != nil {
		return nil, "parse_failed", err
	}
	series := make(map[string]prometheus.Series)
	var values MonitorValues
	var process *float64
	for name, family := range families {
		for _, metric := range family.Metric {
			switch name {
			case "process_start_time_seconds":
				process = prometheus.NonNegativeValue(metric.GetGauge().GetValue())
			case "apisix_http_status":
				err = prometheus.SeriesAdd(series, name, metric, []float64{metric.GetCounter().GetValue()}, nil)
			case "apisix_bandwidth":
				direction := prometheus.Label(metric.Label, "type")
				if direction == "ingress" || direction == "egress" {
					err = prometheus.SeriesAdd(series, name, metric, []float64{metric.GetCounter().GetValue()}, nil)
				}
			case "apisix_http_latency":
				if prometheus.Label(metric.Label, "type") == "request" {
					err = prometheus.HistogramAdd(series, name, metric, 1, true)
				}
			case "apisix_nginx_http_current_connections":
				if prometheus.Label(metric.Label, "state") == "active" {
					prometheus.GaugeAdd(&values.ActiveConnections, metric.GetGauge().GetValue())
				}
			case "apisix_etcd_reachable":
				v := prometheus.NonNegativeValue(metric.GetGauge().GetValue())
				if v != nil && (*v == 0 || *v == 1) && (values.EtcdReachable == nil || *v < *values.EtcdReachable) {
					values.EtcdReachable = v
				}
			case "apisix_upstream_status":
				v := metric.GetGauge().GetValue()
				if v == 0 || v == 1 {
					if values.HealthyUpstreams == nil {
						values.HealthyUpstreams, values.UnhealthyUpstreams = new(float64), new(float64)
					}
					if v == 1 {
						*values.HealthyUpstreams++
					} else {
						*values.UnhealthyUpstreams++
					}
				}
			}
			if err != nil {
				return nil, "parse_failed", err
			}
		}
	}
	if len(series) == 0 && values.ActiveConnections == nil && values.EtcdReachable == nil && values.HealthyUpstreams == nil {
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
			case "apisix_http_status":
				requests += delta.Values[0]
				hasRequests = true
				if code := prometheus.Label(delta.Labels, "code"); code != "" {
					statusRequests += delta.Values[0]
					if strings.HasPrefix(code, "5") {
						failures += delta.Values[0]
					}
				}
			case "apisix_bandwidth":
				switch prometheus.Label(delta.Labels, "type") {
				case "ingress":
					ingress += delta.Values[0]
					hasIngress = true
				case "egress":
					egress += delta.Values[0]
					hasEgress = true
				}
			case "apisix_http_latency":
				duration += delta.Values[0]
				count += delta.Values[1]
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
	return &MonitorRecord{Ts: now.Unix(), Epoch: m.baseline.Epoch(), Data: values}, state, nil
}

// SampleIdentity returns the timestamp and baseline epoch identifying a sample series.
func (r MonitorRecord) SampleIdentity() (int64, string) { return r.Ts, r.Epoch }
