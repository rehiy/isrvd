package monitoring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/prometheus"
)

type gatewaySample interface {
	SampleIdentity() (int64, string)
}

// GatewaySampler 管理单个指标端点的采样状态和历史。解析和聚合由各网关实现。
type GatewaySampler[T gatewaySample] struct {
	url, target string
	interval    int
	store       *HistoryStore
	sample      func([]byte, time.Time) (*T, string, error)
	reset       func()
	persist     func(string, T) any
	mu          sync.RWMutex
	latest      *T
	state       string
	attempt     int64
	lifecycleMu sync.Mutex
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	stopped     atomic.Bool
	collectMu   sync.Mutex
}

func NewGatewaySampler[T gatewaySample](dir, prefix, url string, interval int,
	sample func([]byte, time.Time) (*T, string, error), reset func(), persist func(string, T) any,
) *GatewaySampler[T] {
	m := &GatewaySampler[T]{
		url: url, interval: interval, state: "unconfigured", store: NewHistoryStore(dir, prefix),
		sample: sample, reset: reset, persist: persist,
	}
	if url != "" {
		key := sha256.Sum256([]byte(prefix + "\x00" + url))
		m.target, m.state = hex.EncodeToString(key[:]), "waiting"
	}
	return m
}

func (m *GatewaySampler[T]) Configured() bool {
	return m != nil && m.url != ""
}

// Start 恢复本采集器的历史，并启动只处理本前缀的采集与清理任务。
func (m *GatewaySampler[T]) Start(ctx context.Context) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	if m.cancel != nil || m.stopped.Load() {
		return
	}
	ctx, m.cancel = context.WithCancel(ctx)
	m.wg.Go(func() { RunHistoryCleanup(ctx, m.store.dir, m.store.prefix) })
	if m.Configured() {
		m.wg.Go(func() {
			m.restore(ctx)
			RunSampler(ctx, time.Duration(m.interval)*time.Second, m.Collect)
		})
	}
}

func (m *GatewaySampler[T]) Stop() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	if m.stopped.Swap(true) {
		return
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.wg.Wait()
	m.collectMu.Lock()
	defer m.collectMu.Unlock()
	m.store.Close()
}

func (m *GatewaySampler[T]) scan(ctx context.Context, from, to int64, handle func(T, int64)) error {
	return m.store.Scan(ctx, from, jsonl.StrEq("target", m.target), func(line []byte) bool {
		var record T
		if json.Unmarshal(line, &record) == nil {
			ts, epoch := record.SampleIdentity()
			if epoch != "" && ts >= from && ts <= to {
				handle(record, ts)
			}
		}
		return true
	})
}

func (m *GatewaySampler[T]) restore(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	now := time.Now()
	var latest *T
	var latestTS int64
	err := m.scan(ctx, RetentionCutoff(now), now.Unix(), func(record T, ts int64) {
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
		if m.latest == nil {
			m.latest = latest
		}
		m.mu.Unlock()
	}
}

// Collect 执行一次采样并同步保存成功记录。
func (m *GatewaySampler[T]) Collect(ctx context.Context) {
	m.collectMu.Lock()
	defer m.collectMu.Unlock()
	if !m.Configured() || m.stopped.Load() || ctx.Err() != nil {
		return
	}
	body, err := prometheus.Fetch(ctx, m.url)
	now := time.Now()
	var record *T
	state := "fetch_failed"
	if err == nil {
		record, state, err = m.sample(body, now)
	}
	if ctx.Err() != nil || m.stopped.Load() {
		return
	}
	valid := err == nil && record != nil
	if !valid {
		m.reset()
	}
	m.mu.Lock()
	m.attempt, m.state = now.Unix(), state
	if valid {
		m.latest = record
	}
	m.mu.Unlock()
	if valid {
		_ = m.store.Append(ctx, m.persist(m.target, *record))
	}
}

// GatewayResult 与各网关的公开响应结构保持一致，公开类型供 OpenAPI 生成器读取。
type GatewayResult[T gatewaySample] struct {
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

func (m *GatewaySampler[T]) Result(ctx context.Context, since int64) (*GatewayResult[T], error) {
	if since < 0 {
		return nil, errors.New("监控时间窗口无效")
	}
	now := time.Now()
	resp := &GatewayResult[T]{
		Configured: m.Configured(), Interval: m.interval, State: "unconfigured",
		StorageState: m.store.State(), Stale: true, Records: []T{}, To: now.Unix(),
	}
	if !resp.Configured {
		return resp, ctx.Err()
	}
	m.mu.RLock()
	resp.Latest, resp.LastAttemptAt, resp.State = m.latest, m.attempt, m.state
	m.mu.RUnlock()
	if resp.Latest != nil {
		ts, _ := (*resp.Latest).SampleIdentity()
		resp.Stale = ts > resp.To || resp.To-ts > SampleMaxAge(m.interval)
	}
	if m.interval <= 0 {
		resp.State, resp.Stale = "disabled", true
	}
	if since == 0 {
		return resp, ctx.Err()
	}
	resp.From = WindowStart(now, min(since, RetainDays*86400))
	resp.BucketSeconds = BucketWidth(resp.From, resp.To)
	firstBucket := resp.From / resp.BucketSeconds
	buckets := make([]T, resp.To/resp.BucketSeconds-firstBucket+1)
	add := func(record T, ts int64) {
		i := ts/resp.BucketSeconds - firstBucket
		previous, _ := buckets[i].SampleIdentity()
		if ts >= previous {
			buckets[i] = record
		}
	}
	if err := m.scan(ctx, resp.From, resp.To, add); err != nil {
		return nil, err
	}
	if resp.Latest != nil {
		ts, _ := (*resp.Latest).SampleIdentity()
		if ts >= resp.From && ts <= resp.To {
			add(*resp.Latest, ts)
		}
	}
	resp.StorageState = m.store.State()
	resp.Records = slices.DeleteFunc(buckets, func(record T) bool {
		ts, _ := record.SampleIdentity()
		return ts == 0
	})
	return resp, ctx.Err()
}
