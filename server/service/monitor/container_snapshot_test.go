package monitor

import (
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"

	dockerSvc "isrvd/server/service/docker"
)

func TestContainerSnapshotReadsOnlyFreshSavedSamples(t *testing.T) {
	c := &Collector{
		dockerMonitor: dockerMonitor{ctr: NewHistoryStore(t.TempDir(), ContainerPrefix), index: newContainerSampleIndex()},
		interval:      15 * time.Second,
	}
	defer c.Stop()

	now := time.Now().Unix()
	records := []dockerSvc.ContainerSample{
		{ContainerID: "old", Ts: now - 120, Data: &container.StatsResponse{}},
		{ContainerID: "unknown", Ts: now, Data: &container.StatsResponse{}},
		{ContainerID: "current", Ts: now, Data: &container.StatsResponse{
			CPUStats:    container.CPUStats{OnlineCPUs: 4, SystemUsage: 200, CPUUsage: container.CPUUsage{TotalUsage: 20}},
			PreCPUStats: container.CPUStats{SystemUsage: 100, CPUUsage: container.CPUUsage{TotalUsage: 20}},
			MemoryStats: container.MemoryStats{Limit: 1024, Usage: 128, Stats: map[string]uint64{"inactive_file": 28}},
		}},
	}
	for _, r := range records {
		if err := c.ctr.Append(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	result, err := c.ContainerSnapshot(t.Context())
	if err != nil || !result.Enabled || result.MaxAgeSeconds != 60 || len(result.Samples) != 2 {
		t.Fatalf("unexpected snapshot: %+v (%v)", result, err)
	}
	current, unknown := result.Samples[0], result.Samples[1]
	if current.ID != "current" || current.CPUPercent == nil || *current.CPUPercent != 0 || current.CPUCores != 4 ||
		current.MemoryUsage == nil || *current.MemoryUsage != 100 || current.MemoryLimit != 1024 {
		t.Fatalf("unexpected current sample: %+v", current)
	}
	if unknown.ID != "unknown" || unknown.CPUPercent != nil || unknown.MemoryUsage != nil {
		t.Fatalf("missing metrics reported as zero: %+v", unknown)
	}

	disabled := &Collector{}
	result, err = disabled.ContainerSnapshot(t.Context())
	if err != nil || result.Enabled || result.Samples == nil || len(result.Samples) != 0 {
		t.Fatalf("unexpected disabled snapshot: %+v (%v)", result, err)
	}
}
