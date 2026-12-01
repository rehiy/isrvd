package monitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/prometheus"
)

type gatewaySample interface {
	sampleIdentity() (int64, string)
}

// gatewayMonitor 管理单个指标端点的采样状态和历史。解析和聚合由各网关实现。
type gatewayMonitor[T gatewaySample] struct {
	url, target string
	interval    int
	store       *historyStore
	baseline    metricSnapshot
	mu          sync.RWMutex
	latest      *T
	state       string
	attempt     int64
}

func newGatewayMonitor[T gatewaySample](dir, prefix, url string, interval int) *gatewayMonitor[T] {
	m := &gatewayMonitor[T]{url: url, interval: interval, state: "unconfigured"}
	if url != "" {
		key := sha256.Sum256([]byte(prefix + "\x00" + url))
		m.target, m.state = hex.EncodeToString(key[:]), "waiting"
		m.store = newHistoryStore(dir, prefix)
	}
	return m
}

func (m *gatewayMonitor[T]) scan(ctx context.Context, from, to int64, handle func(T, int64)) error {
	var cursor jsonl.Cursor
	return m.store.scan(ctx, &cursor, from, jsonl.StrEq("target", m.target), func(line []byte) bool {
		var record T
		if json.Unmarshal(line, &record) == nil {
			ts, epoch := record.sampleIdentity()
			if epoch != "" && ts >= from && ts <= to {
				handle(record, ts)
			}
		}
		return true
	})
}

func (m *gatewayMonitor[T]) restore(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	now := time.Now()
	var latest *T
	var latestTS int64
	err := m.scan(ctx, historyCutoff(now), now.Unix(), func(record T, ts int64) {
		if ts >= latestTS {
			latest, latestTS = &record, ts
		}
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			logman.Warn("monitor: gateway history restore failed", "prefix", m.store.prefix, "error", err)
		}
		return
	}
	if latest != nil {
		m.mu.Lock()
		m.latest = latest // 恢复与首次采样在同一协程内顺序执行。
		m.mu.Unlock()
	}
}

func (m *gatewayMonitor[T]) collect(ctx context.Context, sample func([]byte, time.Time) (*T, string, error), persist func(T) any) {
	if ctx.Err() != nil {
		return
	}
	body, err := prometheus.Fetch(ctx, m.url)
	now := time.Now()
	var record *T
	state := "fetch_failed"
	if err == nil {
		record, state, err = sample(body, now)
	}
	if ctx.Err() != nil {
		return
	}
	valid := err == nil && record != nil
	if !valid {
		m.baseline.previous, m.baseline.at = nil, time.Time{}
	}
	m.mu.Lock()
	m.attempt, m.state = now.Unix(), state
	if valid {
		m.latest = record
	}
	m.mu.Unlock()
	if valid {
		_ = m.store.append(ctx, persist(*record))
	}
}

// gatewayMonitorResult 与各网关的公开响应结构保持一致，公开类型供 OpenAPI 生成器读取。
type gatewayMonitorResult[T gatewaySample] struct {
	Configured    bool   `json:"configured"`
	Interval      int    `json:"interval"`
	State         string `json:"state"`
	StorageState  string `json:"storageState"`
	LastAttemptAt int64  `json:"lastAttemptAt"`
	Stale         bool   `json:"stale"`
	Latest        *T     `json:"latest,omitempty"`
	Records       []T    `json:"records"`
	From          int64  `json:"from"`
	To            int64  `json:"to"`
	BucketSeconds int64  `json:"bucketSeconds"`
}

func (m *gatewayMonitor[T]) result(ctx context.Context, since int64) (*gatewayMonitorResult[T], error) {
	if since < 0 {
		return nil, errors.New("监控时间窗口无效")
	}
	now := time.Now()
	resp := &gatewayMonitorResult[T]{
		Configured: m.url != "", Interval: m.interval, State: "unconfigured",
		StorageState: m.store.state(), Stale: true, Records: []T{}, To: now.Unix(),
	}
	if !resp.Configured {
		return resp, ctx.Err()
	}
	m.mu.RLock()
	resp.Latest, resp.LastAttemptAt, resp.State = m.latest, m.attempt, m.state
	m.mu.RUnlock()
	if resp.Latest != nil {
		ts, _ := (*resp.Latest).sampleIdentity()
		resp.Stale = ts > resp.To || resp.To-ts > staleAfter(m.interval)
	}
	if m.interval <= 0 {
		resp.State, resp.Stale = "disabled", true
	}
	if since == 0 {
		return resp, ctx.Err()
	}
	resp.From = historyFrom(now, min(since, retainDays*86400))
	resp.BucketSeconds = bucketWidth(resp.From, resp.To)
	firstBucket := resp.From / resp.BucketSeconds
	buckets := make([]T, resp.To/resp.BucketSeconds-firstBucket+1)
	add := func(record T, ts int64) {
		i := ts/resp.BucketSeconds - firstBucket
		previous, _ := buckets[i].sampleIdentity()
		if ts >= previous {
			buckets[i] = record
		}
	}
	if err := m.scan(ctx, resp.From, resp.To, add); err != nil {
		return nil, err
	}
	if resp.Latest != nil {
		ts, _ := (*resp.Latest).sampleIdentity()
		if ts >= resp.From && ts <= resp.To {
			add(*resp.Latest, ts)
		}
	}
	resp.StorageState = m.store.state()
	resp.Records = slices.DeleteFunc(buckets, func(record T) bool {
		ts, _ := record.sampleIdentity()
		return ts == 0
	})
	return resp, ctx.Err()
}
