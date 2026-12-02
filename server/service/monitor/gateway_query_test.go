package monitor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type testGatewayRecord struct {
	Ts    int64  `json:"ts"`
	Epoch string `json:"epoch"`
}

func (r testGatewayRecord) SampleIdentity() (int64, string) { return r.Ts, r.Epoch }

type testStoredGatewayRecord struct {
	Target string `json:"target"`
	testGatewayRecord
}

func TestHistoryActualWriteFailureAndRecovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "apisix_"+time.Now().Format("2006-01-02")+".jsonl")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	m := NewGatewaySampler[testGatewayRecord](dir, "apisix", "https://apisix.example.invalid/metrics", 5, nil, nil, nil, nil)
	defer m.Stop()
	if m.store.store != nil || m.store.State() != "waiting" {
		t.Fatal("constructor performed history IO")
	}
	now := time.Now().Unix()
	record := testStoredGatewayRecord{Target: m.target, testGatewayRecord: testGatewayRecord{Ts: now, Epoch: "sample"}}
	m.latest = &record.testGatewayRecord
	m.state = "ready"
	if err := m.store.Append(context.Background(), record); err == nil || m.store.State() != "failed" {
		t.Fatal("filesystem write error was hidden by buffering")
	}
	resp, err := m.Result(context.Background(), 0)
	if err != nil || resp.State != "ready" || resp.StorageState != "failed" || resp.Latest == nil {
		t.Fatal("storage failure changed sampling availability")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := m.store.Append(context.Background(), record); err == nil {
		t.Fatal("write retry was not bounded")
	}
	// A successful read must not erase the pending write failure.
	if err := m.store.Scan(t.Context(), now-60, nil, func([]byte) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if m.store.State() != "failed" {
		t.Fatal("read masked the write failure")
	}
	m.store.nextWrite = time.Time{}
	if err := m.store.Append(context.Background(), record); err != nil || m.store.State() != "ready" {
		t.Fatalf("write did not recover: %v", err)
	}
	resp, err = m.Result(context.Background(), 60)
	if err != nil || resp.StorageState != "ready" || len(resp.Records) != 1 {
		t.Fatalf("persisted history unavailable: %+v %v", resp, err)
	}
	m.Stop()
	if err := m.store.Append(context.Background(), record); err == nil {
		t.Fatal("closed history store reopened")
	}
}
