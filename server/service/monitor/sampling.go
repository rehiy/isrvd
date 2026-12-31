package monitor

import (
	"context"
	"sync"
	"time"
)

// CollectionStatus 记录当前采集器的本机或容器采样与历史写入状态。
type CollectionStatus struct {
	State         string `json:"state"`         // disabled / unavailable / waiting / ready / partial / no_data / failed
	StorageState  string `json:"storageState"`  // waiting / ready / failed
	LastAttemptAt int64  `json:"lastAttemptAt"` // 最近一轮采样完成时间（Unix 秒），未完成为 0
	LastSuccessAt int64  `json:"lastSuccessAt"` // 最近取到的样本时间（Unix 秒），未成功为 0
	LastSavedAt   int64  `json:"lastSavedAt"`   // 本次采集器最近写入的样本时间（Unix 秒），未写入为 0
	Stale         bool   `json:"stale"`         // 本轮运行期间最后一次保存的样本已过期
}

// collectionState 保存采集状态，可并发访问。
type collectionState struct {
	mu     sync.Mutex
	status CollectionStatus
}

// LocalCollectionStatus 返回本机和容器的采集状态，无需采集或读取历史。
func (c *Collector) LocalCollectionStatus() (host, containers CollectionStatus) {
	if c == nil {
		unavailable := CollectionStatus{State: "unavailable", StorageState: "waiting"}
		return unavailable, unavailable
	}
	now := time.Now().Unix()
	return c.hostState.snapshot(now, c.interval, c.host != nil, c.host),
		c.containerState.snapshot(now, c.interval, c.docker != nil && c.ctr != nil, c.ctr)
}

// snapshot 返回采集状态，结合开关、可用性与存储情况判定。
func (h *collectionState) snapshot(now int64, interval time.Duration, available bool, store *HistoryStore) CollectionStatus {
	h.mu.Lock()
	status := h.status
	h.mu.Unlock()
	status.StorageState = store.State()
	switch {
	case interval <= 0:
		status.State = "disabled"
	case !available:
		status.State = "unavailable"
	case status.State == "":
		status.State = "waiting"
	}
	if interval > 0 && status.LastSavedAt > 0 {
		status.Stale = status.LastSavedAt > now || now-status.LastSavedAt > SampleMaxAge(int(interval/time.Second))
	}
	return status
}

// complete 记录一次采集的结果，已取消时忽略。
func (h *collectionState) complete(ctx context.Context, state string) {
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	h.status.State, h.status.LastAttemptAt = state, time.Now().Unix()
	h.mu.Unlock()
}

// persist 保存样本并更新采集与存储时间，已取消时忽略。
func (h *collectionState) persist(ctx context.Context, store *HistoryStore, record *Record) {
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	h.status.LastSuccessAt = max(h.status.LastSuccessAt, record.Ts)
	h.mu.Unlock()
	if err := store.Append(ctx, record); err == nil {
		h.mu.Lock()
		h.status.LastSavedAt = max(h.status.LastSavedAt, record.Ts)
		h.mu.Unlock()
	}
}

// RunSampler 立即采样并在同一协程内定时采样，直到上下文取消。
func RunSampler(ctx context.Context, interval time.Duration, sample func(context.Context)) {
	if interval <= 0 || ctx.Err() != nil {
		return
	}
	sample(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() == nil {
				sample(ctx)
			}
		}
	}
}

// minStaleAfter 为超过采集间隔的采样轮次保留最短有效期（秒）。
const minStaleAfter = 60

// SampleMaxAge 返回采集记录判定为过期的秒数（3 倍采集间隔，不低于下限）；
// 采集间隔不合法（采集未启动）时返回 0，表示不过滤。
func SampleMaxAge(interval int) int64 {
	if interval <= 0 {
		return 0
	}
	return max(3*int64(interval), minStaleAfter)
}
