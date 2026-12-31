package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/rehiy/libgo/jsonl"
)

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

// Result 查询指定时间窗口内的网关监控结果，包含最新样本与聚合历史。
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

// scan 遍历时间范围内属于当前目标的历史样本。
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
