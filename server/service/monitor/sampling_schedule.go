package monitor

import (
	"context"
	"time"
)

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
