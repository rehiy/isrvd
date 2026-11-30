package monitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/prometheus"
)

const ApisixPrefix = "apisix"

type ApisixValues struct {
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

type ApisixRecord struct {
	Ts    int64        `json:"ts"`
	Epoch string       `json:"epoch"`
	Data  ApisixValues `json:"data"`
}

type ApisixMonitorResult struct {
	Configured    bool           `json:"configured"`
	Interval      int            `json:"interval"`
	State         string         `json:"state"`
	StorageState  string         `json:"storageState"`
	LastAttemptAt int64          `json:"lastAttemptAt"`
	Stale         bool           `json:"stale"`
	Latest        *ApisixRecord  `json:"latest,omitempty"`
	Records       []ApisixRecord `json:"records"`
	From          int64          `json:"from"`
	To            int64          `json:"to"`
	BucketSeconds int64          `json:"bucketSeconds"`
}

type storedApisixRecord struct {
	Target string `json:"target"`
	ApisixRecord
}

type apisixMonitor struct {
	url      string
	target   string
	interval int
	store    *historyStore
	baseline metricSnapshot
	mu       sync.RWMutex
	latest   *ApisixRecord
	state    string
	attempt  int64
}

func newApisixMonitor(dir, url string, interval int) *apisixMonitor {
	key := sha256.Sum256([]byte(ApisixPrefix + "\x00" + url))
	m := &apisixMonitor{url: url, target: hex.EncodeToString(key[:]), interval: interval, state: "waiting"}
	if url == "" {
		m.state = "unconfigured"
		return m
	}
	m.store = newHistoryStore(dir, ApisixPrefix)
	return m
}

func (m *apisixMonitor) restore(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var latest *ApisixRecord
	now := time.Now()
	err := m.store.scan(ctx, historyCutoff(now), func(line []byte) bool {
		var record storedApisixRecord
		if json.Unmarshal(line, &record) == nil && record.Target == m.target && record.Epoch != "" && record.Ts > 0 && record.Ts <= now.Unix() && (latest == nil || record.Ts >= latest.Ts) {
			latest = &record.ApisixRecord
		}
		return true
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			logman.Warn("monitor: APISIX history restore failed", "error", err)
		}
		return
	}
	m.mu.Lock()
	if latest != nil && (m.latest == nil || latest.Ts > m.latest.Ts) {
		m.latest = latest
	}
	m.mu.Unlock()
}

func (m *apisixMonitor) collect(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	text, err := prometheus.Fetch(ctx, m.url)
	now := time.Now()
	var record *ApisixRecord
	state := "fetch_failed"
	if err == nil {
		record, state, err = m.sample(text, now)
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil || record == nil {
		m.baseline.previous, m.baseline.at = nil, time.Time{}
	}
	m.mu.Lock()
	m.attempt, m.state = now.Unix(), state
	if record != nil && err == nil {
		m.latest = record
	}
	m.mu.Unlock()
	if record != nil && err == nil && m.store != nil {
		_ = m.store.append(ctx, &storedApisixRecord{Target: m.target, ApisixRecord: *record})
	}
}

// sample owns APISIX metric names, labels and health semantics.
func (m *apisixMonitor) sample(text []byte, now time.Time) (*ApisixRecord, string, error) {
	families, err := decodeMetrics(text, map[string]string{
		"process_start_time_seconds": "gauge", "apisix_http_status": "counter", "apisix_bandwidth": "counter",
		"apisix_http_latency": "histogram", "apisix_nginx_http_current_connections": "gauge",
		"apisix_etcd_reachable": "gauge", "apisix_upstream_status": "gauge",
	})
	if err != nil {
		return nil, "parse_failed", err
	}
	series := make(map[string]metricSeries)
	var values ApisixValues
	var process *float64
	for name, family := range families {
		for _, metric := range family.Metric {
			switch name {
			case "process_start_time_seconds":
				process = finiteMetricValue(metric.GetGauge().GetValue())
			case "apisix_http_status":
				err = addMetricSeries(series, name, metric, []float64{metric.GetCounter().GetValue()}, nil)
			case "apisix_bandwidth":
				direction := metricLabel(metric.Label, "type")
				if direction == "ingress" || direction == "egress" {
					err = addMetricSeries(series, name, metric, []float64{metric.GetCounter().GetValue()}, nil)
				}
			case "apisix_http_latency":
				if metricLabel(metric.Label, "type") == "request" {
					err = addHistogram(series, name, metric, 1, true)
				}
			case "apisix_nginx_http_current_connections":
				if metricLabel(metric.Label, "state") == "active" {
					addMetricGauge(&values.ActiveConnections, metric.GetGauge().GetValue())
				}
			case "apisix_etcd_reachable":
				v := finiteMetricValue(metric.GetGauge().GetValue())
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
	deltas, period := m.baseline.update(series, process, now, m.interval)
	if period > 0 {
		var requests, statusRequests, failures, ingress, egress, duration, count float64
		var hasRequests, hasIngress, hasEgress bool
		var bounds []float64
		buckets := make(map[float64]float64)
		compatible := true
		for _, delta := range deltas {
			switch delta.name {
			case "apisix_http_status":
				requests += delta.values[0]
				hasRequests = true
				if code := metricLabel(delta.labels, "code"); code != "" {
					statusRequests += delta.values[0]
					if strings.HasPrefix(code, "5") {
						failures += delta.values[0]
					}
				}
			case "apisix_bandwidth":
				switch metricLabel(delta.labels, "type") {
				case "ingress":
					ingress += delta.values[0]
					hasIngress = true
				case "egress":
					egress += delta.values[0]
					hasEgress = true
				}
			case "apisix_http_latency":
				duration += delta.values[0]
				count += delta.values[1]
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
	return &ApisixRecord{Ts: now.Unix(), Epoch: m.baseline.epoch, Data: values}, state, nil
}

// ApisixMonitor reads APISIX cache and its own history; queries never scrape upstream.
func (c *Collector) ApisixMonitor(ctx context.Context, since int64) (*ApisixMonitorResult, error) {
	if c == nil || c.apisix == nil {
		return nil, ErrMonitorUnavailable
	}
	if since < 0 {
		return nil, errors.New("监控时间窗口无效")
	}
	m, now := c.apisix, time.Now()
	resp := &ApisixMonitorResult{Configured: m.url != "", Interval: m.interval, State: "unconfigured", StorageState: m.store.state(), Stale: true, Records: []ApisixRecord{}, To: now.Unix()}
	if !resp.Configured {
		return resp, ctx.Err()
	}
	m.mu.RLock()
	resp.Latest, resp.LastAttemptAt, resp.State = m.latest, m.attempt, m.state
	m.mu.RUnlock()
	if resp.Latest != nil {
		resp.Stale = now.Unix()-resp.Latest.Ts > int64(max(m.interval*3, 60))
	}
	if m.interval <= 0 {
		resp.State, resp.Stale = "disabled", true
	}
	if since == 0 {
		return resp, ctx.Err()
	}
	if m.store == nil {
		return nil, ErrMonitorUnavailable
	}
	resp.From = max(now.Unix()-min(since, int64(retainDays*86400)), historyCutoff(now))
	resp.BucketSeconds = max((resp.To-resp.From+samplePoints-1)/samplePoints, 1)
	firstBucket := resp.From / resp.BucketSeconds
	buckets := make([]ApisixRecord, resp.To/resp.BucketSeconds-firstBucket+1)
	if err := m.store.scan(ctx, resp.From, func(line []byte) bool {
		var record storedApisixRecord
		if json.Unmarshal(line, &record) == nil && record.Target == m.target && record.Epoch != "" && record.Ts >= resp.From && record.Ts <= resp.To {
			i := record.Ts/resp.BucketSeconds - firstBucket
			if record.Ts >= buckets[i].Ts {
				buckets[i] = record.ApisixRecord
			}
		}
		return true
	}); err != nil {
		return nil, err
	}
	if record := resp.Latest; record != nil && record.Ts >= resp.From && record.Ts <= resp.To {
		i := record.Ts/resp.BucketSeconds - firstBucket
		if record.Ts >= buckets[i].Ts {
			buckets[i] = *record
		}
	}
	resp.StorageState = m.store.state()
	resp.Records = slices.DeleteFunc(buckets, func(record ApisixRecord) bool { return record.Ts == 0 })
	return resp, ctx.Err()
}
