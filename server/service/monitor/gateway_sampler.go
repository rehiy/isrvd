package monitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rehiy/libgo/logman"
)

// gatewaySample 由各网关的监控记录实现，提供采样时间与基线纪元。
type gatewaySample interface {
	SampleIdentity() (int64, string)
}

// GatewaySampler 管理单个指标端点的采样状态和历史。解析和聚合由各网关实现。
type GatewaySampler[T gatewaySample] struct {
	url, target string
	interval    int
	store       *HistoryStore
	fetch       func(context.Context, string) ([]byte, error)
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

// NewGatewaySampler 创建网关采样器；历史按前缀与 URL 的摘要区分目标，地址变更后不混用。
func NewGatewaySampler[T gatewaySample](dir, prefix, url string, interval int,
	fetch func(context.Context, string) ([]byte, error),
	sample func([]byte, time.Time) (*T, string, error), reset func(), persist func(string, T) any,
) *GatewaySampler[T] {
	m := &GatewaySampler[T]{
		url: url, interval: interval, state: "unconfigured", store: NewHistoryStore(dir, prefix),
		fetch: fetch, sample: sample, reset: reset, persist: persist,
	}
	if url != "" {
		key := sha256.Sum256([]byte(prefix + "\x00" + url))
		m.target, m.state = hex.EncodeToString(key[:]), "waiting"
	}
	return m
}

// Configured 判断采集器是否配置了有效的指标端点地址。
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

// Stop 取消采样与清理任务并等待后台协程退出。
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

// restore 启动时从历史恢复最近一次样本，已有新样本时不覆盖。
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
	body, err := m.fetch(ctx, m.url)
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
