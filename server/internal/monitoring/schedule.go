package monitoring

import (
	"context"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/rehiy/libgo/logman"
)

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

// RunSampler 立即采样并在同一协程内定时采样，直到上下文取消。
func RunSampler(ctx context.Context, interval time.Duration, sample func(context.Context)) {
	if interval <= 0 || ctx.Err() != nil {
		return
	}
	sample(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() == nil {
				sample(ctx)
			}
		}
	}
}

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
