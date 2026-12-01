package monitor

import (
	"context"
	"time"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
	"isrvd/server/internal/monitoring"
)

// ContainerSnapshotResult 是概览使用的同一引擎上的最近容器样本。
type ContainerSnapshotResult struct {
	Enabled       bool                      `json:"enabled"`       // 后台采集是否开启
	Ts            int64                     `json:"ts"`            // 服务端查询时间（Unix 秒）
	MaxAgeSeconds int64                     `json:"maxAgeSeconds"` // 样本有效期（秒），禁用时为 0
	Samples       []ContainerSnapshotSample `json:"samples"`       // 可用样本，无样本时为 []
}

type ContainerSnapshotSample struct {
	ID          string   `json:"id"`                    // 完整容器 ID
	Ts          int64    `json:"ts"`                    // 采样时间（Unix 秒）
	CPUPercent  *float64 `json:"cpuPercent,omitempty"`  // 所用 CPU 核数 × 100
	CPUCores    uint32   `json:"cpuCores,omitempty"`    // Docker 引擎逻辑核数
	MemoryUsage *uint64  `json:"memoryUsage,omitempty"` // 扣除非活跃文件缓存后的字节数
	MemoryLimit uint64   `json:"memoryLimit,omitempty"` // 容器内存上限（字节）
}

// ContainerSnapshot 只读取后台采样，无需请求 Docker。
func (c *Collector) ContainerSnapshot(ctx context.Context) (*ContainerSnapshotResult, error) {
	if c == nil {
		return nil, monitoring.ErrUnavailable
	}
	now := time.Now()
	result := &ContainerSnapshotResult{
		Enabled: c.interval > 0, Ts: now.Unix(), MaxAgeSeconds: monitoring.SampleMaxAge(int(c.interval / time.Second)),
		Samples: []ContainerSnapshotSample{},
	}
	if !result.Enabled {
		return result, ctx.Err()
	}
	records, err := c.latestContainerRecords(ctx, now)
	if err != nil {
		return nil, err
	}
	result.Samples = make([]ContainerSnapshotSample, 0, len(records))
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data := record.Data
		usedCores, cores, cpuOK := containerCPUUsage(data)
		sample := ContainerSnapshotSample{
			ID: record.ContainerID, Ts: record.Ts, CPUCores: cores, MemoryLimit: data.MemoryStats.Limit,
		}
		if cpuOK {
			sample.CPUPercent = new(usedCores * 100)
		}
		if data.MemoryStats.Limit > 0 || data.MemoryStats.Usage > 0 {
			sample.MemoryUsage = new(docker.ContainerMemoryUsage(data.MemoryStats))
		}
		result.Samples = append(result.Samples, sample)
	}
	return result, nil
}

// containerCPUUsage 在基线可用时计算占用核数。核数未知时仍可计算比例，供兼容旧样本。
func containerCPUUsage(data *container.StatsResponse) (used float64, logical uint32, ok bool) {
	cpu, previous := data.CPUStats, data.PreCPUStats
	logical = cpu.OnlineCPUs
	if logical == 0 {
		logical = uint32(len(cpu.CPUUsage.PercpuUsage))
	}
	if previous.SystemUsage == 0 || cpu.SystemUsage <= previous.SystemUsage || cpu.CPUUsage.TotalUsage < previous.CPUUsage.TotalUsage {
		return 0, logical, false
	}
	used = float64(cpu.CPUUsage.TotalUsage-previous.CPUUsage.TotalUsage) * float64(max(logical, 1)) / float64(cpu.SystemUsage-previous.SystemUsage)
	return used, logical, true
}
