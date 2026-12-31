package monitor

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/tidwall/gjson"
)

// History 查询最近 sinceSeconds 秒的历史监控记录；containerID 为空时查询主机。
func (c *Collector) History(ctx context.Context, containerID string, sinceSeconds int64) ([]Record, error) {
	now := time.Now()
	if containerID == "" {
		return readRecordHistory(ctx, c.host, now, sinceSeconds, jsonl.StrEq("container_id", ""))
	}
	if len(containerID) >= 64 {
		return readRecordHistory(ctx, c.ctr, now, sinceSeconds, jsonl.StrEq("container_id", containerID))
	}

	// 短 ID 必须在整个保留期内唯一，即使冲突的容器不在请求窗口内。
	var fullID string
	ambiguous := false
	buckets := newRecordBuckets(now, sinceSeconds)
	matchPrefix := func(line []byte) bool {
		id := gjson.GetBytes(line, "container_id")
		return id.Type == gjson.String && strings.HasPrefix(id.Str, containerID)
	}
	err := c.ctr.Scan(ctx, RetentionCutoff(now), matchPrefix, func(line []byte) bool {
		record, ok := decodeRecord(line)
		if !ok || record.Ts > buckets.to || !strings.HasPrefix(record.ContainerID, containerID) {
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
		return nil, ErrUnavailable
	}
	current, err := c.docker.ContainerInspect(ctx, id)
	if err != nil {
		return nil, err
	}
	name = strings.TrimPrefix(name, "/")
	if current.ContainerJSONBase == nil || name == "" || strings.TrimPrefix(current.Name, "/") != name {
		return nil, errors.New("容器名称与 ID 不匹配")
	}
	return readContainerHistory(ctx, c.ctr, name, sinceSeconds)
}

// LatestHostSample 只读取保留期内最后保存的主机样本，不触发采集。
func (c *Collector) LatestHostSample(ctx context.Context) (*HostSample, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	now := time.Now().Unix()
	record, err := ReadLatest[Record](ctx, c.host, func(line []byte) bool {
		record, ok := decodeRecord(line)
		return ok && record.ContainerID == "" && record.Ts <= now
	})
	if err != nil || record == nil {
		return nil, err
	}
	return decodeHostSample(*record)
}

// ─── 辅助函数 ───

// readRecordHistory 按保留窗口扫描并降采样，每个时间桶保留最新记录。
func readRecordHistory(ctx context.Context, s *HistoryStore, now time.Time, since int64, filter jsonl.Filter) ([]Record, error) {
	buckets := newRecordBuckets(now, since)
	err := s.Scan(ctx, buckets.from, filter, func(line []byte) bool {
		if record, ok := decodeRecord(line); ok {
			buckets.add(record)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	return buckets.records(), ctx.Err()
}

// recordBuckets 按固定时间宽度降采样，每个分桶保留最新一条记录。
type recordBuckets struct {
	from, to, width int64
	points          []Record
}

// newRecordBuckets 按时间窗口创建降采样分桶。
func newRecordBuckets(now time.Time, since int64) recordBuckets {
	from, to := WindowStart(now, since), now.Unix()
	return recordBuckets{from: from, to: to, width: BucketWidth(from, to), points: make([]Record, SamplePoints)}
}

// add 将记录放入对应分桶，同桶保留最新一条。
func (b recordBuckets) add(record Record) {
	if record.Ts < b.from || record.Ts > b.to {
		return
	}
	bucket := min((record.Ts-b.from)/b.width, SamplePoints-1)
	if record.Ts >= b.points[bucket].Ts {
		b.points[bucket] = record
	}
}

// records 返回非空分桶的记录，按时间排序。
func (b recordBuckets) records() []Record {
	return slices.DeleteFunc(b.points, func(record Record) bool { return record.Ts == 0 })
}

// readContainerHistory 按原始记录中的名称查询不同实例的历史，保留各实例 ID。
func readContainerHistory(ctx context.Context, s *HistoryStore, name string, sinceSeconds int64) ([]Record, error) {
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
	return readRecordHistory(ctx, s, time.Now(), sinceSeconds, filter)
}
