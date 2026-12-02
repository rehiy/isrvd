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
	return readContainerHistoryByName(ctx, c.ctr, name, sinceSeconds)
}

// LatestHostRecord 只读取保留期内最后保存的有效主机记录。
func (c *Collector) LatestHostRecord(ctx context.Context) (*Record, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	now := time.Now().Unix()
	return ReadLatest[Record](ctx, c.host, func(line []byte) bool {
		var record Record
		return json.Unmarshal(line, &record) == nil && validRecord(record) && record.ContainerID == "" && record.Ts <= now
	})
}

// ─── 辅助函数 ───

func validRecord(record Record) bool {
	return record.Ts > 0 && len(record.Data) > 0 && string(record.Data) != "null"
}

// readRecordHistory 按保留窗口扫描并降采样，每个时间桶保留最新记录。
func readRecordHistory(ctx context.Context, s *HistoryStore, now time.Time, since int64, filter jsonl.Filter) ([]Record, error) {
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
	from, to := WindowStart(now, since), now.Unix()
	return recordBuckets{from: from, to: to, width: BucketWidth(from, to), points: make([]Record, SamplePoints)}
}

func (b recordBuckets) add(record Record) {
	if record.Ts < b.from || record.Ts > b.to {
		return
	}
	bucket := min((record.Ts-b.from)/b.width, SamplePoints-1)
	if record.Ts >= b.points[bucket].Ts {
		b.points[bucket] = record
	}
}

func (b recordBuckets) records() []Record {
	return slices.DeleteFunc(b.points, func(record Record) bool { return record.Ts == 0 })
}

// readContainerHistoryByName 按原始记录中的名称查询不同实例的历史，保留各实例 ID。
func readContainerHistoryByName(ctx context.Context, s *HistoryStore, name string, sinceSeconds int64) ([]Record, error) {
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
