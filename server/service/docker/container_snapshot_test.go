package docker

import (
	"context"
	"errors"
	"testing"

	"github.com/docker/docker/api/types/container"
)

func TestProjectContainerSamplesKeepsMissingAndZero(t *testing.T) {
	records := []ContainerSample{
		{ContainerID: "unknown", Ts: 10, Data: &container.StatsResponse{}},
		{ContainerID: "zero", Ts: 11, Data: &container.StatsResponse{
			CPUStats:    container.CPUStats{OnlineCPUs: 4, SystemUsage: 200, CPUUsage: container.CPUUsage{TotalUsage: 10}},
			PreCPUStats: container.CPUStats{SystemUsage: 100, CPUUsage: container.CPUUsage{TotalUsage: 10}},
			MemoryStats: container.MemoryStats{Limit: 100},
		}},
	}
	samples, err := ProjectContainerSamples(t.Context(), records)
	if err != nil || len(samples) != 2 {
		t.Fatalf("projection: %+v (%v)", samples, err)
	}
	if samples[0].CPUPercent != nil || samples[0].MemoryUsage != nil {
		t.Fatal("missing counters must not become zero")
	}
	if samples[1].CPUPercent == nil || *samples[1].CPUPercent != 0 || samples[1].MemoryUsage == nil || *samples[1].MemoryUsage != 0 || samples[1].CPUCores != 4 {
		t.Fatalf("known zero samples lost: %+v", samples[1])
	}
	empty, err := ProjectContainerSamples(t.Context(), nil)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatal("empty projection must remain an empty array")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ProjectContainerSamples(ctx, records); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled projection: %v", err)
	}
}
