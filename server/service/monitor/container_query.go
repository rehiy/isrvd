package monitor

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/tidwall/gjson"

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
func (c *Collector) LatestContainerSamples(ctx context.Context, now time.Time) ([]ContainerSample, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	if c.interval <= 0 {
		return nil, ctx.Err()
	}
	return c.SavedContainerSamples(ctx, now)
}

// ContainerSampleFilter 根据已保存的 Swarm 节点 ID 或旧记录的容器 ID 筛选候选样本。
type ContainerSampleFilter func(containerID, swarmNodeID string) bool

// ScanContainerSamples 逐条读取自 cutoff 起保存且通过 match 的容器样本。
func (c *Collector) ScanContainerSamples(ctx context.Context, cutoff int64, match ContainerSampleFilter, visit func(ContainerSample)) error {
	if c == nil || c.ctr == nil {
		return ErrUnavailable
	}
	var filter jsonl.Filter
	if match != nil {
		filter = func(line []byte) bool {
			// 新记录只提取节点 ID。旧记录再按容器 ID 匹配，归属由解码后的样本确认。
			if nodeID := gjson.GetBytes(line, "swarm.nodeID").Str; nodeID != "" {
				return match("", nodeID)
			}
			return match(gjson.GetBytes(line, "container_id").Str, "")
		}
	}
	return c.ctr.Scan(ctx, cutoff, filter, func(line []byte) bool {
		if sample, ok := decodeContainerSample(line); ok && sample.Ts >= cutoff {
			visit(sample)
		}
		return true
	})
}

// SavedContainerSamples 共用同一增量索引，采样关闭时仍可读取保存的样本。
func (c *Collector) SavedContainerSamples(ctx context.Context, now time.Time) ([]ContainerSample, error) {
	if c == nil || c.index == nil {
		return nil, ErrUnavailable
	}
	cutoff := RetentionCutoff(now)
	if stale := SampleMaxAge(int(c.interval / time.Second)); stale > 0 {
		cutoff = max(cutoff, now.Unix()-stale)
	}
	return c.index.read(ctx, c.ctr, now.Unix(), cutoff)
}

// containerSampleIndex 聚合各容器最后保存记录，文件读取由 JSONL 游标负责。
type containerSampleIndex struct {
	gate   chan struct{}
	cursor jsonl.Cursor
	cutoff int64
	latest map[string]ContainerSample
}

// newContainerSampleIndex 创建容器最新样本索引。
func newContainerSampleIndex() *containerSampleIndex {
	return &containerSampleIndex{
		gate:   make(chan struct{}, 1),
		latest: make(map[string]ContainerSample),
	}
}

// read 增量扫描历史并返回各容器在 cutoff 之后的最新样本。
func (i *containerSampleIndex) read(ctx context.Context, s *HistoryStore, now, cutoff int64) ([]ContainerSample, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	select {
	case i.gate <- struct{}{}:
		defer func() { <-i.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	// 时钟回拨时，增量游标需要重新覆盖此前已跳过的时间。
	if i.cutoff > cutoff {
		i.cursor = jsonl.Cursor{}
		clear(i.latest)
	}
	i.cutoff = cutoff
	err := s.ScanIncremental(ctx, &i.cursor, cutoff, nil, func(line []byte) bool {
		if record, ok := decodeContainerSample(line); ok && record.ContainerID != "" &&
			record.Ts >= i.latest[record.ContainerID].Ts {
			i.latest[record.ContainerID] = record
		}
		return true
	})
	if err != nil {
		return nil, err
	}

	records := make([]ContainerSample, 0, len(i.latest))
	for id, record := range i.latest {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if record.Ts < cutoff {
			delete(i.latest, id)
		} else if record.Ts <= now {
			records = append(records, record)
		}
	}
	slices.SortFunc(records, func(a, b ContainerSample) int { return strings.Compare(a.ContainerID, b.ContainerID) })
	return records, ctx.Err()
}
