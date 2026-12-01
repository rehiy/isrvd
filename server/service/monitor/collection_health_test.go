package monitor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"isrvd/server/internal/monitoring"
)

func TestCollectionHealthSeparatesSamplingFromStorage(t *testing.T) {
	dir := t.TempDir()
	store := monitoring.NewHistoryStore(dir, HostPrefix)
	t.Cleanup(store.Close)
	c := &Collector{host: store, interval: 5 * time.Second}
	host, containers := c.LocalCollectionStatus()
	if host.State != "waiting" || host.StorageState != "waiting" || containers.State != "unavailable" {
		t.Fatalf("unexpected initial status: %+v %+v", host, containers)
	}

	now := time.Now()
	path := filepath.Join(dir, HostPrefix+"_"+now.Format("2006-01-02")+".jsonl")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	record := &Record{Ts: now.Unix(), Data: []byte("{}")}
	c.hostHealth.persist(t.Context(), store, record)
	c.hostHealth.complete(t.Context(), "ready")
	host, _ = c.LocalCollectionStatus()
	if host.State != "ready" || host.StorageState != "failed" || host.LastSuccessAt != record.Ts ||
		host.LastSavedAt != 0 || host.LastAttemptAt < record.Ts {
		t.Fatalf("sampling success was not distinguished from failed write: %+v", host)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// 写入重试由历史存储包验证，此处用新实例检查健康状态。
	store = monitoring.NewHistoryStore(dir, HostPrefix)
	t.Cleanup(store.Close)
	c.host = store
	c.hostHealth.persist(t.Context(), store, record)
	host = c.hostHealth.snapshot(record.Ts+61, c.interval, true, store)
	if host.StorageState != "ready" || host.LastSavedAt != record.Ts || !host.Stale {
		t.Fatalf("unexpected stale storage snapshot: %+v", host)
	}
	disabled, _ := (&Collector{}).LocalCollectionStatus()
	if disabled.State != "disabled" || disabled.Stale || disabled.LastSavedAt != 0 {
		t.Fatalf("unexpected disabled status: %+v", disabled)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c.hostHealth.complete(ctx, "failed")
	if host, _ := c.LocalCollectionStatus(); host.State != "ready" {
		t.Fatalf("cancelled collection overwrote state: %+v", host)
	}
}
