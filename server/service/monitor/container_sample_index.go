package monitor

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/rehiy/libgo/jsonl"

	"isrvd/server/service/docker"
)

// containerSampleIndex 聚合各容器最后保存记录，文件读取由 JSONL 游标负责。
type containerSampleIndex struct {
	gate   chan struct{}
	cursor jsonl.Cursor
	cutoff int64
	latest map[string]docker.ContainerSample
}

func newContainerSampleIndex() *containerSampleIndex {
	return &containerSampleIndex{
		gate:   make(chan struct{}, 1),
		latest: make(map[string]docker.ContainerSample),
	}
}

func (i *containerSampleIndex) read(ctx context.Context, s *HistoryStore, now, cutoff int64) ([]docker.ContainerSample, error) {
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
		var record docker.ContainerSample
		if json.Unmarshal(line, &record) == nil && record.ContainerID != "" && record.Data != nil &&
			record.Ts >= i.latest[record.ContainerID].Ts {
			i.latest[record.ContainerID] = record
		}
		return true
	})
	if err != nil {
		return nil, err
	}

	records := make([]docker.ContainerSample, 0, len(i.latest))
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
	slices.SortFunc(records, func(a, b docker.ContainerSample) int { return strings.Compare(a.ContainerID, b.ContainerID) })
	return records, ctx.Err()
}
