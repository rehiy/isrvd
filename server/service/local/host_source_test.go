package local

import (
	"context"
	"errors"
	"testing"
)

func TestReadHostStatsHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	stats, err := HostStatsRead(ctx)
	if stats != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled source read: %v, %v", stats, err)
	}
}
