package monitor

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/rehiy/libgo/jsonl"
)

// historyOffsetStride 是历史文件稀疏索引的字节间隔。
const historyOffsetStride = 256 * 1024

// historyOffset 记录一个行边界，以及从文件开头到此处的最晚时间。
type historyOffset struct {
	end   int64
	maxTS int64
}

// historyDayOffsets 是一天历史文件的稀疏索引，文件变化后失效。
type historyDayOffsets struct {
	info    os.FileInfo
	offsets []historyOffset
}

// historyOffsets 为每个保留日保存稀疏的行边界。maxTS 是从文件开头到
// 偏移处的最大时间戳，因此容器采样以完成顺序写入或时钟回拨时也不会漏读。
type historyOffsets struct {
	mu   sync.Mutex
	days map[string]*historyDayOffsets
}

// scan 从 cutoff 所在日期开始逐日扫描历史文件。
func (i *historyOffsets) scan(ctx context.Context, s *jsonl.Store, cutoff int64, filter jsonl.Filter, handle jsonl.LineHandler) error {
	now := time.Now()
	cutoff = max(cutoff, RetentionCutoff(now))
	if cutoff > now.Unix() {
		return ctx.Err()
	}
	const dateLayout = "2006-01-02"
	i.prune(time.Unix(RetentionCutoff(now), 0).In(now.Location()).Format(dateLayout))
	from := time.Unix(cutoff, 0).In(now.Location())
	day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
	today := now.Format(dateLayout)
	for ; day.Format(dateLayout) <= today; day = day.AddDate(0, 0, 1) {
		date := day.Format(dateLayout)
		if err := ctx.Err(); err != nil {
			return err
		}
		stopped, err := i.scanDay(ctx, s.FilePath(date), date, cutoff, filter, handle)
		if stopped || err != nil {
			return err
		}
	}
	return ctx.Err()
}

// scanDay 从索引偏移处扫描单日文件，并补充新读取部分的索引；返回 handle 是否要求停止扫描。
func (i *historyOffsets) scanDay(ctx context.Context, path, date string, cutoff int64, filter jsonl.Filter, handle jsonl.LineHandler) (bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	day, offsets := i.snapshot(date, info)
	pos := offsetForTime(offsets, cutoff)
	var indexed historyOffset
	if len(offsets) != 0 {
		indexed = offsets[len(offsets)-1]
	}
	var added []historyOffset
	defer func() { i.extend(date, day, added) }()

	scanner := bufio.NewScanner(io.NewSectionReader(file, pos, info.Size()-pos))
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	scanner.Split(splitCompleteHistoryLine)

	maxTS := indexed.maxTS
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		line := scanner.Bytes()
		pos += int64(len(line)) + 1
		line = bytes.TrimSuffix(line, []byte{'\r'})
		ts, valid := jsonl.ParseTimestamp(line, "ts")
		if pos > indexed.end {
			if valid {
				maxTS = max(maxTS, ts)
			}
			if pos-indexed.end >= historyOffsetStride {
				indexed = historyOffset{end: pos, maxTS: maxTS}
				added = append(added, indexed)
			}
		}
		if valid && ts >= cutoff && (filter == nil || filter(line)) && !handle(line) {
			return true, ctx.Err()
		}
	}
	if err := scanner.Err(); err != nil {
		return false, err
	}
	return false, ctx.Err()
}

// snapshot 返回单日索引的快照，文件被替换或截断时重建。
func (i *historyOffsets) snapshot(date string, info os.FileInfo) (*historyDayOffsets, []historyOffset) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.days == nil {
		i.days = make(map[string]*historyDayOffsets)
	}
	day := i.days[date]
	// 旋转、替换或截断使旧偏移失效。尺寸相同但修改时间变化也从头索引。
	if day == nil || !os.SameFile(day.info, info) || info.Size() < day.info.Size() ||
		(info.Size() == day.info.Size() && !info.ModTime().Equal(day.info.ModTime())) {
		day = &historyDayOffsets{}
		i.days[date] = day
	}
	day.info = info
	return day, day.offsets
}

// extend 追加新读取区间的索引，日索引已被重建时放弃。
func (i *historyOffsets) extend(date string, day *historyDayOffsets, added []historyOffset) {
	if len(added) == 0 {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.days[date] != day {
		return
	}
	// 并发读取可能已经扩展同一区间，只追加尚未索引的偏移。
	if n := len(day.offsets); n != 0 {
		last := day.offsets[n-1].end
		first := sort.Search(len(added), func(k int) bool { return added[k].end > last })
		added = added[first:]
	}
	day.offsets = append(day.offsets, added...)
}

// prune 清除 first 之前的日期索引。
func (i *historyOffsets) prune(first string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for date := range i.days {
		if date < first {
			delete(i.days, date)
		}
	}
}

// ─── 辅助函数 ───

// offsetForTime 返回可能包含 cutoff 之后数据的最早偏移。
func offsetForTime(offsets []historyOffset, cutoff int64) int64 {
	first := sort.Search(len(offsets), func(k int) bool { return offsets[k].maxTS >= cutoff })
	if first == 0 {
		return 0
	}
	return offsets[first-1].end
}

// 保留换行符之前的所有字节来计算精确偏移，忽略尚未写完的末行。
func splitCompleteHistoryLine(data []byte, _ bool) (advance int, token []byte, err error) {
	if end := bytes.IndexByte(data, '\n'); end >= 0 {
		return end + 1, data[:end], nil
	}
	return 0, nil, nil
}
