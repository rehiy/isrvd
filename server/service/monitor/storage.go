package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/rehiy/libgo/jsonl"
	"github.com/rehiy/libgo/logman"
	"github.com/tidwall/gjson"
)

const (
	// retainDays 文件保留天数
	retainDays = 3
	// samplePoints 监控历史查询目标返回点数
	samplePoints = 300
	// HostPrefix 主机监控文件前缀
	HostPrefix = "host"
	// ContainerPrefix 容器监控文件前缀
	ContainerPrefix = "ctr"
)

// ErrMonitorUnavailable 监控存储未就绪。
var ErrMonitorUnavailable = errors.New("监控采集器未启动")

// Record 通用监控记录（一行 NDJSON）
// Data 为原始 JSON，存储时不感知具体数据结构
type Record struct {
	Ts          int64           `json:"ts"`                     // 采集时间戳（Unix 秒）
	Data        json.RawMessage `json:"data"`                   // 原始监控数据（主机或容器）
	ContainerID string          `json:"container_id,omitempty"` // 仅容器监控有值
	Swarm       *SwarmReplica   `json:"swarm,omitempty"`        // Swarm 容器采样时的任务身份
}

type statsRecord struct {
	Ts          int64                    `json:"ts"`
	Data        *container.StatsResponse `json:"data"`
	ContainerID string                   `json:"container_id"`
	Swarm       *SwarmReplica            `json:"swarm,omitempty"`
}

// recordIndex 聚合各容器最后保存记录，文件读取由 JSONL 游标负责。
type recordIndex struct {
	gate   chan struct{}
	cursor jsonl.Cursor
	cutoff int64
	latest map[string]statsRecord
}

func newRecordIndex() *recordIndex {
	return &recordIndex{
		gate:   make(chan struct{}, 1),
		latest: make(map[string]statsRecord),
	}
}

// latestContainerRecords 供 Prometheus 出口和 Swarm 最新值共用同一增量索引。
func (c *Collector) latestContainerRecords(ctx context.Context, now time.Time) ([]statsRecord, error) {
	if c == nil || c.index == nil {
		return nil, ErrMonitorUnavailable
	}
	cutoff := historyCutoff(now)
	if stale := staleAfter(int(c.interval / time.Second)); stale > 0 {
		cutoff = max(cutoff, now.Unix()-stale)
	}
	return c.index.read(ctx, c.ctr, now.Unix(), cutoff)
}

func (i *recordIndex) read(ctx context.Context, s *historyStore, now, cutoff int64) ([]statsRecord, error) {
	if s == nil {
		return nil, ErrMonitorUnavailable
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
	err := s.scan(ctx, &i.cursor, cutoff, nil, func(line []byte) bool {
		var record statsRecord
		if json.Unmarshal(line, &record) == nil && record.ContainerID != "" && record.Data != nil &&
			record.Ts >= i.latest[record.ContainerID].Ts {
			i.latest[record.ContainerID] = record
		}
		return true
	})
	if err != nil {
		return nil, err
	}

	records := make([]statsRecord, 0, len(i.latest))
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
	slices.SortFunc(records, func(a, b statsRecord) int { return strings.Compare(a.ContainerID, b.ContainerID) })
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
	var cursor jsonl.Cursor
	var fullID string
	ambiguous := false
	buckets := newRecordBuckets(now, sinceSeconds)
	matchPrefix := func(line []byte) bool {
		id := gjson.GetBytes(line, "container_id")
		return id.Type == gjson.String && strings.HasPrefix(id.Str, containerID)
	}
	err := c.ctr.scan(ctx, &cursor, historyCutoff(now), matchPrefix, func(line []byte) bool {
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
		return nil, ErrMonitorUnavailable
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

// cleanOldFiles 删除 dir 下所有 *_YYYY-MM-DD.jsonl 中超过 retainDays 天的旧文件
func cleanOldFiles(dir string) {
	for _, prefix := range []string{HostPrefix, ContainerPrefix, ApisixPrefix, CaddyPrefix} {
		if err := jsonl.CleanOlderThan(dir, historyNaming(prefix), retainDays); err != nil {
			logman.Warn("monitor: clean old files failed", "dir", dir, "prefix", prefix, "error", err)
		}
	}
}

// ─── 辅助函数 ───

func (c *Collector) latestHost(ctx context.Context) (*Record, error) {
	if c == nil {
		return nil, ErrMonitorUnavailable
	}
	var latest *Record
	now := time.Now().Unix()
	err := c.host.read(ctx, func(store *jsonl.Store) error {
		records, err := store.DecodeTailDays[Record](retainDays, 1, func(line []byte) bool {
			var record Record
			return json.Unmarshal(line, &record) == nil && validRecord(record) && record.ContainerID == "" && record.Ts <= now
		})
		if len(records) != 0 {
			latest = &records[0]
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return latest, ctx.Err()
}

func validRecord(record Record) bool {
	return record.Ts > 0 && len(record.Data) > 0 && string(record.Data) != "null"
}

// readHistory 按保留窗口扫描并降采样，每个时间桶保留最新记录。
func readHistory(ctx context.Context, s *historyStore, now time.Time, since int64, filter jsonl.Filter) ([]Record, error) {
	buckets := newRecordBuckets(now, since)
	var cursor jsonl.Cursor
	err := s.scan(ctx, &cursor, buckets.from, filter, func(line []byte) bool {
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
	from, to := historyFrom(now, since), now.Unix()
	return recordBuckets{from: from, to: to, width: bucketWidth(from, to), points: make([]Record, samplePoints)}
}

func (b recordBuckets) add(record Record) {
	if record.Ts < b.from || record.Ts > b.to {
		return
	}
	bucket := min((record.Ts-b.from)/b.width, samplePoints-1)
	if record.Ts >= b.points[bucket].Ts {
		b.points[bucket] = record
	}
}

func (b recordBuckets) records() []Record {
	return slices.DeleteFunc(b.points, func(record Record) bool { return record.Ts == 0 })
}

func historyFrom(now time.Time, since int64) int64 {
	return max(now.Unix()-max(since, 1), historyCutoff(now))
}

func bucketWidth(from, to int64) int64 {
	return max((to-from+samplePoints-1)/samplePoints, 1)
}

// historyCutoff 和文件保留规则一致，以本地日期为边界。
func historyCutoff(now time.Time) int64 {
	year, month, day := now.Date()
	return time.Date(year, month, day-retainDays+1, 0, 0, 0, 0, now.Location()).Unix()
}

// readContainerNameSince 按原始记录中的名称查询不同实例的历史，保留各实例 ID。
func readContainerNameSince(ctx context.Context, s *historyStore, name string, sinceSeconds int64) ([]Record, error) {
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
