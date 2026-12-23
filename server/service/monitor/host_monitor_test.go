package monitor

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHostStatCollectNowCachesAndCoalesces(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32

	c := &Collector{
		hostMonitor: hostMonitor{
			readHostStat: func(ctx context.Context) (*Record, error) {
				n := calls.Add(1)
				select {
				case started <- struct{}{}:
				default:
				}
				<-release
				return &Record{Ts: int64(1000 + n), Data: json.RawMessage(`{"ok":true}`)}, nil
			},
		},
	}

	const concurrency = 4
	results := make([]*Record, concurrency)
	var wg sync.WaitGroup
	for i := range concurrency {
		wg.Go(func() {
			results[i] = c.HostStatCollectNow(t.Context())
		})
	}

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("inflight host read did not start")
	}
	close(release)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent reads triggered %d samples, want 1", got)
	}
	for i, record := range results {
		if record == nil || record.Ts != 1001 {
			t.Fatalf("result[%d] = %+v, want Ts=1001", i, record)
		}
	}

	// 短 TTL 内再次查询直接命中缓存，不重复采集。
	cached := c.HostStatCollectNow(t.Context())
	if cached == nil || cached.Ts != 1001 || calls.Load() != 1 {
		t.Fatalf("cached read = %+v (calls=%d), want Ts=1001 with calls=1", cached, calls.Load())
	}

	// 模拟缓存过期后触发新一轮采样。
	c.sampleMu.Lock()
	c.latestAt = time.Now().Add(-hostRealtimeCacheTTL - time.Second)
	c.sampleMu.Unlock()

	refreshed := c.HostStatCollectNow(t.Context())
	if refreshed == nil || refreshed.Ts != 1002 || calls.Load() != 2 {
		t.Fatalf("refreshed read = %+v (calls=%d), want Ts=1002 with calls=2", refreshed, calls.Load())
	}
}

func TestHostStatCollectNowReusesBackgroundSample(t *testing.T) {
	var calls atomic.Int32
	c := &Collector{
		hostMonitor: hostMonitor{
			readHostStat: func(ctx context.Context) (*Record, error) {
				calls.Add(1)
				return &Record{Ts: 2000, Data: json.RawMessage(`{"source":"live"}`)}, nil
			},
		},
	}

	c.storeLatest(&Record{Ts: 1999, Data: json.RawMessage(`{"source":"background"}`)})
	got := c.HostStatCollectNow(t.Context())
	if got == nil || got.Ts != 1999 || string(got.Data) != `{"source":"background"}` {
		t.Fatalf("unexpected cached background sample: %+v", got)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 live reads, got %d", calls.Load())
	}
}

func TestHostStatCollectNowRespectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var calls atomic.Int32
	c := &Collector{
		hostMonitor: hostMonitor{
			readHostStat: func(ctx context.Context) (*Record, error) {
				calls.Add(1)
				return &Record{Ts: 1}, nil
			},
		},
	}

	if got := c.HostStatCollectNow(ctx); got != nil {
		t.Fatalf("canceled context returned %+v, want nil", got)
	}
	if calls.Load() != 0 {
		t.Fatalf("canceled context triggered %d reads", calls.Load())
	}
}
