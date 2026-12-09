package docker

import (
	"testing"

	"github.com/docker/docker/api/types/container"
)

func TestContainerMemoryUsage(t *testing.T) {
	tests := []struct {
		name  string
		stats container.MemoryStats
		want  uint64
	}{
		{"no cache", container.MemoryStats{Usage: 100}, 100},
		{"cgroup v2", container.MemoryStats{Usage: 100, Stats: map[string]uint64{"total_inactive_file": 30, "inactive_file": 20}}, 70},
		{"cgroup v1 fallback", container.MemoryStats{Usage: 100, Stats: map[string]uint64{"inactive_file": 20}}, 80},
		{"cache larger than usage", container.MemoryStats{Usage: 100, Stats: map[string]uint64{"total_inactive_file": 150}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ContainerMemoryUsage(tt.stats); got != tt.want {
				t.Fatalf("ContainerMemoryUsage() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestContainerCPUUsage(t *testing.T) {
	tests := []struct {
		name          string
		data          container.StatsResponse
		wantUsed      float64
		wantLogical   uint32
		wantAvailable bool
	}{
		{
			name: "normal",
			data: container.StatsResponse{
				CPUStats:    container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 200}, SystemUsage: 1000, OnlineCPUs: 4},
				PreCPUStats: container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 100}, SystemUsage: 500},
			},
			wantUsed: 0.8, wantLogical: 4, wantAvailable: true,
		},
		{
			name: "online cpus fallback",
			data: container.StatsResponse{
				CPUStats:    container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 200, PercpuUsage: []uint64{0, 0}}, SystemUsage: 1000},
				PreCPUStats: container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 100}, SystemUsage: 500},
			},
			wantUsed: 0.4, wantLogical: 2, wantAvailable: true,
		},
		{
			name: "no baseline",
			data: container.StatsResponse{
				CPUStats: container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 200}, SystemUsage: 1000, OnlineCPUs: 4},
			},
			wantLogical: 4,
		},
		{
			name: "system usage not advanced",
			data: container.StatsResponse{
				CPUStats:    container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 200}, SystemUsage: 500, OnlineCPUs: 4},
				PreCPUStats: container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 100}, SystemUsage: 500},
			},
			wantLogical: 4,
		},
		{
			name: "total usage reset",
			data: container.StatsResponse{
				CPUStats:    container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 50}, SystemUsage: 1000, OnlineCPUs: 4},
				PreCPUStats: container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 100}, SystemUsage: 500},
			},
			wantLogical: 4,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			used, logical, ok := ContainerCPUUsage(&tt.data)
			if ok != tt.wantAvailable || logical != tt.wantLogical {
				t.Fatalf("ContainerCPUUsage() = %v, %d, %v; want %v, %d, %v", used, logical, ok, tt.wantUsed, tt.wantLogical, tt.wantAvailable)
			}
			if ok && used != tt.wantUsed {
				t.Fatalf("ContainerCPUUsage() used = %v, want %v", used, tt.wantUsed)
			}
			if !ok && used != 0 {
				t.Fatalf("unavailable baseline returned used %v", used)
			}
		})
	}
}
