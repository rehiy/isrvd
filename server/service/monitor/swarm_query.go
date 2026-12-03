package monitor

import (
	"context"
	"time"

	"isrvd/pkgs/docker"
	"isrvd/server/service/swarm"
)

// ContainerSamples 为 Swarm 资源查询提供只读容器采样。
type ContainerSamples interface {
	LatestContainerSamples(context.Context, time.Time) ([]ContainerSample, error)
	ScanContainerSamples(context.Context, int64, ContainerSampleFilter, func(ContainerSample)) error
}

// SwarmResourceMonitor 聚合本地 Docker 引擎上的 Swarm 任务采样，支持 Manager 和 Worker。
type SwarmResourceMonitor struct {
	docker  *docker.DockerService
	samples ContainerSamples
}

// NewSwarmResourceMonitor 由调用方注入 Docker 客户端和容器采样读取器。
func NewSwarmResourceMonitor(dockerRaw *docker.DockerService, samples ContainerSamples) *SwarmResourceMonitor {
	return &SwarmResourceMonitor{docker: dockerRaw, samples: samples}
}

// Inspect 只读取来源与历史，领域投影由 Swarm 转换器完成。
func (m *SwarmResourceMonitor) Inspect(ctx context.Context, since int64) (*swarm.SwarmResourcesResult, error) {
	if m == nil || m.docker == nil || m.samples == nil {
		return nil, ErrUnavailable
	}
	source, err := swarm.LocalTaskSourceRead(ctx, m.docker, since > 0)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	converter := swarm.NewResourceConverter(source, now.Unix(), since)
	if source.NodeID == "" {
		return converter.Result(), nil
	}
	if converter.NeedsLatest() {
		latest, err := m.samples.LatestContainerSamples(ctx, now)
		if err != nil {
			return nil, err
		}
		for _, sample := range latest {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			converter.LatestSampleAdd(sample)
		}
	}
	if since > 0 {
		err := m.samples.ScanContainerSamples(ctx, now.Unix()-since, converter.MayMatchHistory, converter.HistorySampleAdd)
		if err != nil {
			return nil, err
		}
	}
	return converter.Result(), ctx.Err()
}
