package docker

import (
	"context"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/docker"
)

// ContainerSample 是 Docker 容器采样的数据与归属类型。
type ContainerSample struct {
	Ts          int64                     `json:"ts"`
	Data        *container.StatsResponse  `json:"data"`
	ContainerID string                    `json:"container_id"`
	Swarm       *docker.SwarmTaskIdentity `json:"swarm,omitempty"`
}

// ContainerSnapshotSample 是一个容器在某一时刻的资源用量，无法取得的项为 nil。
type ContainerSnapshotSample struct {
	ID          string   `json:"id"`                    // 完整容器 ID
	Ts          int64    `json:"ts"`                    // 采样时间（Unix 秒）
	CPUPercent  *float64 `json:"cpuPercent,omitempty"`  // 所用 CPU 核数 × 100
	CPUCores    uint32   `json:"cpuCores,omitempty"`    // Docker 引擎逻辑核数
	MemoryUsage *uint64  `json:"memoryUsage,omitempty"` // 扣除非活跃文件缓存后的字节数
	MemoryLimit uint64   `json:"memoryLimit,omitempty"` // 容器内存上限（字节）
}

// ProjectContainerSamples 只转换已读取的容器样本，保留缺样与零用量。
func ProjectContainerSamples(ctx context.Context, records []ContainerSample) ([]ContainerSnapshotSample, error) {
	samples := make([]ContainerSnapshotSample, 0, len(records))
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data := record.Data
		usedCores, cores, cpuOK := docker.ContainerCPUUsage(data)
		sample := ContainerSnapshotSample{
			ID: record.ContainerID, Ts: record.Ts, CPUCores: cores, MemoryLimit: data.MemoryStats.Limit,
		}
		if cpuOK {
			sample.CPUPercent = new(usedCores * 100)
		}
		if data.MemoryStats.Limit > 0 || data.MemoryStats.Usage > 0 {
			sample.MemoryUsage = new(docker.ContainerMemoryUsage(data.MemoryStats))
		}
		samples = append(samples, sample)
	}
	return samples, nil
}
