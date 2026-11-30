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
	url      string
	target   string
	interval int
	store    *historyStore
	baseline metricSnapshot
	mu       sync.RWMutex
	latest   *CaddyRecord
	state    string
	attempt  int64
}

func newCaddyMonitor(dir, url string, interval int) *caddyMonitor {
	key := sha256.Sum256([]byte(CaddyPrefix + "\x00" + url))
	m := &caddyMonitor{url: url, target: hex.EncodeToString(key[:]), interval: interval, state: "waiting"}
	if url == "" {
		m.state = "unconfigured"
		return m
	}
	m.store = newHistoryStore(dir, CaddyPrefix)
	return m
}

func (m *caddyMonitor) restore(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var latest *CaddyRecord
	now := time.Now()
	err := m.store.scan(ctx, historyCutoff(now), func(line []byte) bool {
		var record storedCaddyRecord
		if json.Unmarshal(line, &record) == nil && record.Target == m.target && record.Epoch != "" && record.Ts > 0 && record.Ts <= now.Unix() && (latest == nil || record.Ts >= latest.Ts) {
			latest = &record.CaddyRecord
		}
		return true
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			logman.Warn("monitor: Caddy history restore failed", "error", err)
		}
		return
	}
	m.mu.Lock()
	if latest != nil && (m.latest == nil || latest.Ts > m.latest.Ts) {
		m.latest = latest
	}
	m.mu.Unlock()
}

func (m *caddyMonitor) collect(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	text, err := prometheus.Fetch(ctx, m.url)
	now := time.Now()
	var record *CaddyRecord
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
		_ = m.store.append(ctx, &storedCaddyRecord{Target: m.target, CaddyRecord: *record})
	}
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
	if since < 0 {
		return nil, errors.New("监控时间窗口无效")
	}
	m, now := c.caddy, time.Now()
	resp := &CaddyMonitorResult{Configured: m.url != "", Interval: m.interval, State: "unconfigured", StorageState: m.store.state(), Stale: true, Records: []CaddyRecord{}, To: now.Unix()}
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
	buckets := make([]CaddyRecord, resp.To/resp.BucketSeconds-firstBucket+1)
	if err := m.store.scan(ctx, resp.From, func(line []byte) bool {
		var record storedCaddyRecord
		if json.Unmarshal(line, &record) == nil && record.Target == m.target && record.Epoch != "" && record.Ts >= resp.From && record.Ts <= resp.To {
			i := record.Ts/resp.BucketSeconds - firstBucket
			if record.Ts >= buckets[i].Ts {
				buckets[i] = record.CaddyRecord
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
	resp.Records = slices.DeleteFunc(buckets, func(record CaddyRecord) bool { return record.Ts == 0 })
	return resp, ctx.Err()
}
