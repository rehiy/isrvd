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

type collectionHealth struct {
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
	return c.hostHealth.snapshot(now, c.interval, c.host != nil, c.host),
		c.containerHealth.snapshot(now, c.interval, c.docker != nil && c.ctr != nil, c.ctr)
}

func (h *collectionHealth) snapshot(now int64, interval time.Duration, available bool, store *historyStore) CollectionStatus {
	h.mu.Lock()
	status := h.status
	h.mu.Unlock()
	status.StorageState = store.state()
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

func (h *collectionHealth) complete(ctx context.Context, state string) {
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	h.status.State, h.status.LastAttemptAt = state, time.Now().Unix()
	h.mu.Unlock()
}

func (h *collectionHealth) persist(ctx context.Context, store *historyStore, record *Record) {
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	h.status.LastSuccessAt = max(h.status.LastSuccessAt, record.Ts)
	h.mu.Unlock()
	if err := store.append(ctx, record); err == nil {
		h.mu.Lock()
		h.status.LastSavedAt = max(h.status.LastSavedAt, record.Ts)
		h.mu.Unlock()
	}
}
