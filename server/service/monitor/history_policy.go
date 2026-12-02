package monitor

import (
	"context"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/rehiy/libgo/logman"
)

const (
	// RetainDays 是历史文件保留的自然日数量。
	RetainDays = 3
	// SamplePoints 是历史查询的目标返回点数。
	SamplePoints = 300
)

// WindowStart 按保留规则限制查询窗口起点。
func WindowStart(now time.Time, since int64) int64 {
	return max(now.Unix()-max(since, 1), RetentionCutoff(now))
}

// BucketWidth 根据目标点数计算时间桶宽度，最少 1 秒。
func BucketWidth(from, to int64) int64 {
	return max((to-from+SamplePoints-1)/SamplePoints, 1)
}

// RetentionCutoff 和文件保留规则一致，以本地日期为边界。
func RetentionCutoff(now time.Time) int64 {
	year, month, day := now.Date()
	return time.Date(year, month, day-RetainDays+1, 0, 0, 0, 0, now.Location()).Unix()
}

// RunHistoryCleanup 立即清理指定来源的历史，并在每天轮转后再次清理。
func RunHistoryCleanup(ctx context.Context, dir string, prefixes ...string) {
	if ctx.Err() != nil {
		return
	}
	cleanOldFiles(dir, prefixes...)
	timer := time.NewTimer(time.Until(nextCleanup(time.Now())))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			cleanOldFiles(dir, prefixes...)
			timer.Reset(time.Until(nextCleanup(time.Now())))
		}
	}
}

// ─── 辅助函数 ───

// nextCleanup 每天 00:05 清理，给日期轮转保留 5 分钟余量。
func nextCleanup(now time.Time) time.Time {
	year, month, day := now.Date()
	next := time.Date(year, month, day, 0, 5, 0, 0, now.Location())
	if !next.After(now) {
		next = time.Date(year, month, day+1, 0, 5, 0, 0, now.Location())
	}
	return next
}

// cleanOldFiles 删除 dir 下所有 *_YYYY-MM-DD.jsonl 中超过 RetainDays 天的旧文件
func cleanOldFiles(dir string, prefixes ...string) {
	for _, prefix := range prefixes {
		if err := jsonl.CleanOlderThan(dir, historyNaming(prefix), RetainDays); err != nil {
			logman.Warn("monitor: clean old files failed", "dir", dir, "prefix", prefix, "error", err)
		}
	}
}
