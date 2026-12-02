package monitor

import (
	"context"
	"encoding/json"
	"time"

	"isrvd/server/service/docker"
)

// ContainerSnapshotResult 是概览使用的同一引擎上的最近容器样本。
type ContainerSnapshotResult struct {
	Enabled       bool                             `json:"enabled"`       // 后台采集是否开启
	Ts            int64                            `json:"ts"`            // 服务端查询时间（Unix 秒）
	MaxAgeSeconds int64                            `json:"maxAgeSeconds"` // 样本有效期（秒），禁用时为 0
	Samples       []docker.ContainerSnapshotSample `json:"samples"`       // 可用样本，无样本时为 []
}

// ContainerSnapshot 只读取后台采样，无需请求 Docker。
func (c *Collector) ContainerSnapshot(ctx context.Context) (*ContainerSnapshotResult, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	now := time.Now()
	result := &ContainerSnapshotResult{
		Enabled: c.interval > 0, Ts: now.Unix(), MaxAgeSeconds: SampleMaxAge(int(c.interval / time.Second)),
		Samples: []docker.ContainerSnapshotSample{},
	}
	if !result.Enabled {
		return result, ctx.Err()
	}
	records, err := c.LatestContainerSamples(ctx, now)
	if err != nil {
		return nil, err
	}
	result.Samples, err = docker.ProjectContainerSamples(ctx, records)
	return result, err
}

// LatestContainerSamples 返回后台采样开启时仍有效的容器样本。
func (c *Collector) LatestContainerSamples(ctx context.Context, now time.Time) ([]docker.ContainerSample, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	if c.interval <= 0 {
		return nil, ctx.Err()
	}
	return c.LatestContainerRecords(ctx, now)
}

// ScanContainerSamples 逐条读取自 cutoff 起保存的容器样本。
func (c *Collector) ScanContainerSamples(ctx context.Context, cutoff int64, visit func(Record)) error {
	if c == nil || c.ctr == nil {
		return ErrUnavailable
	}
	return c.ctr.Scan(ctx, cutoff, nil, func(line []byte) bool {
		var record Record
		if json.Unmarshal(line, &record) == nil && record.Ts >= cutoff {
			visit(record)
		}
		return true
	})
}

// LatestContainerRecords 共用同一增量索引，采样关闭时指标出口仍可读取记录。
func (c *Collector) LatestContainerRecords(ctx context.Context, now time.Time) ([]docker.ContainerSample, error) {
	if c == nil || c.index == nil {
		return nil, ErrUnavailable
	}
	cutoff := RetentionCutoff(now)
	if stale := SampleMaxAge(int(c.interval / time.Second)); stale > 0 {
		cutoff = max(cutoff, now.Unix()-stale)
	}
	return c.index.read(ctx, c.ctr, now.Unix(), cutoff)
}
