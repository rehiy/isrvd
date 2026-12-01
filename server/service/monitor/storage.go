package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/tidwall/gjson"

	"isrvd/pkgs/docker"
	"isrvd/server/internal/monitoring"
)

const (
	// HostPrefix 主机监控文件前缀
	HostPrefix = "host"
	// ContainerPrefix 容器监控文件前缀
	ContainerPrefix = "ctr"
)

// Record 通用监控记录（一行 NDJSON）
// Data 为原始 JSON，存储时不感知具体数据结构
type Record struct {
	Ts          int64                     `json:"ts"`                     // 采集时间戳（Unix 秒）
	Data        json.RawMessage           `json:"data"`                   // 原始监控数据（主机或容器）
	ContainerID string                    `json:"container_id,omitempty"` // 仅容器监控有值
	Swarm       *docker.SwarmTaskIdentity `json:"swarm,omitempty"`        // Swarm 容器采样时的任务身份
}

// recordIndex 聚合各容器最后保存记录，文件读取由 JSONL 游标负责。
type recordIndex struct {
	gate   chan struct{}
	cursor jsonl.Cursor
	cutoff int64
	latest map[string]monitoring.ContainerSample
}

func newRecordIndex() *recordIndex {
	return &recordIndex{
		gate:   make(chan struct{}, 1),
		latest: make(map[string]monitoring.ContainerSample),
	}
}

// LatestContainerSamples 返回后台采样开启时仍有效的容器样本。
func (c *Collector) LatestContainerSamples(ctx context.Context, now time.Time) ([]monitoring.ContainerSample, error) {
	if c == nil {
		return nil, monitoring.ErrUnavailable
	}
	if c.interval <= 0 {
		return nil, ctx.Err()
	}
	return c.latestContainerRecords(ctx, now)
}

// ScanContainerSamples 逐条读取自 cutoff 起保存的容器样本。
func (c *Collector) ScanContainerSamples(ctx context.Context, cutoff int64, visit func(monitoring.ContainerRecord)) error {
	if c == nil || c.ctr == nil {
		return monitoring.ErrUnavailable
	}
	return c.ctr.Scan(ctx, cutoff, nil, func(line []byte) bool {
		var record monitoring.ContainerRecord
		if json.Unmarshal(line, &record) == nil && record.Ts >= cutoff {
			visit(record)
		}
		return true
	})
}

// latestContainerRecords 共用同一增量索引，采样关闭时指标出口仍可读取记录。
func (c *Collector) latestContainerRecords(ctx context.Context, now time.Time) ([]monitoring.ContainerSample, error) {
	if c == nil || c.index == nil {
		return nil, monitoring.ErrUnavailable
	}
	cutoff := monitoring.RetentionCutoff(now)
	if stale := monitoring.SampleMaxAge(int(c.interval / time.Second)); stale > 0 {
		cutoff = max(cutoff, now.Unix()-stale)
	}
	return c.index.read(ctx, c.ctr, now.Unix(), cutoff)
}

func (i *recordIndex) read(ctx context.Context, s *monitoring.HistoryStore, now, cutoff int64) ([]monitoring.ContainerSample, error) {
	if s == nil {
		return nil, monitoring.ErrUnavailable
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
		var record monitoring.ContainerSample
		if json.Unmarshal(line, &record) == nil && record.ContainerID != "" && record.Data != nil &&
			record.Ts >= i.latest[record.ContainerID].Ts {
			i.latest[record.ContainerID] = record
		}
		return true
	})
	if err != nil {
		return nil, err
	}

	records := make([]monitoring.ContainerSample, 0, len(i.latest))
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
	slices.SortFunc(records, func(a, b monitoring.ContainerSample) int { return strings.Compare(a.ContainerID, b.ContainerID) })
	return records, ctx.Err()
}

// History 查询最近 sinceSeconds 秒的历史监控记录；containerID 为空时查询主机。
func (c *Collector) History(ctx context.Context, containerID string, sinceSeconds int64) ([]Record, error) {
	now := time.Now()
	if containerID == "" {
		return readHistory(ctx, c.host, now, sinceSeconds, jsonl.StrEq("container_id", ""))
	}
	if len(containerID) >= 64 {
		return readHistory(ctx, c.ctr, now, sinceSeconds, jsonl.StrEq("container_id", containerID))
	}

	// 短 ID 必须在整个保留期内唯一，即使冲突的容器不在请求窗口内。
	var fullID string
	ambiguous := false
	buckets := newRecordBuckets(now, sinceSeconds)
	matchPrefix := func(line []byte) bool {
		id := gjson.GetBytes(line, "container_id")
		return id.Type == gjson.String && strings.HasPrefix(id.Str, containerID)
	}
	err := c.ctr.Scan(ctx, monitoring.RetentionCutoff(now), matchPrefix, func(line []byte) bool {
		var record Record
		if json.Unmarshal(line, &record) != nil || !validRecord(record) ||
			record.Ts > buckets.to || !strings.HasPrefix(record.ContainerID, containerID) {
			return true
		}
		if fullID != "" && fullID != record.ContainerID {
			ambiguous = true
			return false
		}
		fullID = record.ContainerID
		buckets.add(record)
		return true
	})
	if err != nil {
		return nil, err
	}
	if ambiguous {
		return nil, errors.New("容器 ID 不明确")
	}
	if fullID == "" {
		return nil, ctx.Err()
	}
	return buckets.records(), ctx.Err()
}

// HistoryByName 显式查询同名容器历次重建的历史，先核对当前实例名称。
func (c *Collector) HistoryByName(ctx context.Context, id, name string, sinceSeconds int64) ([]Record, error) {
	if c == nil || c.docker == nil {
		return nil, monitoring.ErrUnavailable
	}
	current, err := c.docker.ContainerInspect(ctx, id)
	if err != nil {
		return nil, err
	}
	name = strings.TrimPrefix(name, "/")
	if current.ContainerJSONBase == nil || name == "" || strings.TrimPrefix(current.Name, "/") != name {
		return nil, errors.New("容器名称与 ID 不匹配")
	}
	return readContainerNameSince(ctx, c.ctr, name, sinceSeconds)
}

// ─── 辅助函数 ───

func (c *Collector) latestHost(ctx context.Context) (*Record, error) {
	if c == nil {
		return nil, monitoring.ErrUnavailable
	}
	now := time.Now().Unix()
	return monitoring.ReadLatest[Record](ctx, c.host, func(line []byte) bool {
		var record Record
		return json.Unmarshal(line, &record) == nil && validRecord(record) && record.ContainerID == "" && record.Ts <= now
	})
}

func validRecord(record Record) bool {
	return record.Ts > 0 && len(record.Data) > 0 && string(record.Data) != "null"
}

// readHistory 按保留窗口扫描并降采样，每个时间桶保留最新记录。
func readHistory(ctx context.Context, s *monitoring.HistoryStore, now time.Time, since int64, filter jsonl.Filter) ([]Record, error) {
	buckets := newRecordBuckets(now, since)
	err := s.Scan(ctx, buckets.from, filter, func(line []byte) bool {
		var record Record
		if json.Unmarshal(line, &record) == nil && validRecord(record) {
			buckets.add(record)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	return buckets.records(), ctx.Err()
}

type recordBuckets struct {
	from, to, width int64
	points          []Record
}

func newRecordBuckets(now time.Time, since int64) recordBuckets {
	from, to := monitoring.WindowStart(now, since), now.Unix()
	return recordBuckets{from: from, to: to, width: monitoring.BucketWidth(from, to), points: make([]Record, monitoring.SamplePoints)}
}

func (b recordBuckets) add(record Record) {
	if record.Ts < b.from || record.Ts > b.to {
		return
	}
	bucket := min((record.Ts-b.from)/b.width, monitoring.SamplePoints-1)
	if record.Ts >= b.points[bucket].Ts {
		b.points[bucket] = record
	}
}

func (b recordBuckets) records() []Record {
	return slices.DeleteFunc(b.points, func(record Record) bool { return record.Ts == 0 })
}

// readContainerNameSince 按原始记录中的名称查询不同实例的历史，保留各实例 ID。
func readContainerNameSince(ctx context.Context, s *monitoring.HistoryStore, name string, sinceSeconds int64) ([]Record, error) {
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		return nil, nil
	}
	filter := func(line []byte) bool {
		value := gjson.GetBytes(line, "data.name")
		if value.Type != gjson.String || strings.TrimPrefix(value.Str, "/") != name {
			return false
		}
		id := gjson.GetBytes(line, "container_id")
		return id.Type == gjson.String && id.Str != ""
	}
	return readHistory(ctx, s, time.Now(), sinceSeconds, filter)
}
