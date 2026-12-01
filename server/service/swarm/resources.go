package swarm

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"isrvd/pkgs/docker"
	"isrvd/server/internal/monitoring"
)

// SwarmResourcePoint 是同一引擎上同服务副本的用量合计。计数区分缺样与零用量。
type SwarmResourcePoint struct {
	Ts            int64    `json:"ts"`
	CPUCores      float64  `json:"cpuCores"`
	MemoryBytes   uint64   `json:"memoryBytes"`
	CPUSamples    int      `json:"cpuSamples"`
	MemorySamples int      `json:"memorySamples"`
	CPUTasks      []string `json:"cpuTasks,omitempty"`
	MemoryTasks   []string `json:"memoryTasks,omitempty"`
}

// SwarmServiceResources 按服务聚合本节点的最新值和历史。
type SwarmServiceResources struct {
	ID      string               `json:"id"`
	Latest  SwarmResourcePoint   `json:"latest"`
	History []SwarmResourcePoint `json:"history"`
}

// SwarmResourcesResult 通过 Docker Swarm 节点 ID 区分引擎和去重。
type SwarmResourcesResult struct {
	NodeID   string                  `json:"nodeID"`
	Services []SwarmServiceResources `json:"services"`
}

// ContainerSamples 为 Swarm 资源查询提供只读容器采样。
type ContainerSamples interface {
	LatestContainerSamples(context.Context, time.Time) ([]monitoring.ContainerSample, error)
	ScanContainerSamples(context.Context, int64, func(monitoring.ContainerRecord)) error
}

// ResourceMonitor 聚合本地 Docker 引擎上的 Swarm 任务采样，支持 Manager 和 Worker。
type ResourceMonitor struct {
	docker  *docker.DockerService
	samples ContainerSamples
}

// NewResourceMonitor 由调用方注入 Docker 客户端和容器采样读取器。
func NewResourceMonitor(dockerRaw *docker.DockerService, samples ContainerSamples) *ResourceMonitor {
	return &ResourceMonitor{docker: dockerRaw, samples: samples}
}

// Inspect 只读已有容器采样，按本节点的 Swarm 服务 ID 汇总。
func (m *ResourceMonitor) Inspect(ctx context.Context, since int64) (*SwarmResourcesResult, error) {
	if m == nil || m.docker == nil || m.samples == nil {
		return nil, monitoring.ErrUnavailable
	}
	info, err := m.docker.Info(ctx)
	if err != nil {
		return nil, err
	}
	result := &SwarmResourcesResult{NodeID: info.Swarm.NodeID, Services: []SwarmServiceResources{}}
	if result.NodeID == "" {
		return result, nil
	}
	containers, err := m.docker.ContainerList(ctx, since > 0, `{"label":["com.docker.swarm.service.id"]}`)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]*docker.SwarmTaskIdentity)
	running := make(map[string]*docker.SwarmTaskIdentity)
	for _, ct := range containers {
		replica := docker.SwarmTaskIdentityFromLabels(ct.Labels)
		if replica == nil || replica.NodeID != result.NodeID {
			continue
		}
		owners[ct.ID] = replica
		if ct.State == "running" {
			running[ct.ID] = replica
		}
	}

	services := make(map[string]*SwarmServiceResources)
	now := time.Now()
	if len(running) > 0 {
		latest, err := m.samples.LatestContainerSamples(ctx, now)
		if err != nil {
			return nil, err
		}
		samples := make(map[string]swarmTaskSample)
		for _, record := range latest {
			if replica := running[record.ContainerID]; replica != nil {
				if record.Swarm == nil || *record.Swarm == *replica {
					keepSwarmSample(samples, replica, record)
				}
			}
		}
		for id, point := range sumSwarmSamples(samples) {
			swarmService(services, id).Latest = point
		}
	}
	if since > 0 {
		if err := readSwarmResourceHistory(ctx, m.samples, owners, services, result.NodeID, now.Unix(), since); err != nil {
			return nil, err
		}
	}
	for _, service := range services {
		slices.SortFunc(service.History, func(a, b SwarmResourcePoint) int { return cmp.Compare(a.Ts, b.Ts) })
		result.Services = append(result.Services, *service)
	}
	slices.SortFunc(result.Services, func(a, b SwarmServiceResources) int { return cmp.Compare(a.ID, b.ID) })
	return result, ctx.Err()
}

func swarmService(services map[string]*SwarmServiceResources, id string) *SwarmServiceResources {
	service := services[id]
	if service == nil {
		service = &SwarmServiceResources{ID: id, History: []SwarmResourcePoint{}}
		services[id] = service
	}
	return service
}

type swarmTaskSample struct {
	serviceID string
	point     SwarmResourcePoint
}

func keepSwarmSample(samples map[string]swarmTaskSample, replica *docker.SwarmTaskIdentity, record monitoring.ContainerSample) {
	if record.Ts >= samples[replica.TaskID].point.Ts {
		samples[replica.TaskID] = swarmTaskSample{serviceID: replica.ServiceID, point: swarmResourceSample(record)}
	}
}

func sumSwarmSamples(samples map[string]swarmTaskSample) map[string]SwarmResourcePoint {
	totals := make(map[string]SwarmResourcePoint)
	for taskID, sample := range samples {
		total, point := totals[sample.serviceID], sample.point
		if point.CPUSamples != 0 {
			total.CPUCores += point.CPUCores
			total.CPUTasks = append(total.CPUTasks, taskID)
		}
		if point.MemorySamples != 0 {
			total.MemoryBytes += point.MemoryBytes
			total.MemoryTasks = append(total.MemoryTasks, taskID)
		}
		total.Ts = max(total.Ts, point.Ts)
		totals[sample.serviceID] = total
	}
	for id, point := range totals {
		slices.Sort(point.CPUTasks)
		slices.Sort(point.MemoryTasks)
		point.CPUSamples = len(point.CPUTasks)
		point.MemorySamples = len(point.MemoryTasks)
		totals[id] = point
	}
	return totals
}

func readSwarmResourceHistory(ctx context.Context, source ContainerSamples, owners map[string]*docker.SwarmTaskIdentity, services map[string]*SwarmServiceResources, nodeID string, now, since int64) error {
	// 每个任务每个 Unix 时间桶只保留最新的样本。旧记录按仍可查到的容器标签归档。
	width := max(60, (since+119)/120)
	cutoff := now - since
	buckets := make(map[int64]map[string]swarmTaskSample)
	if err := source.ScanContainerSamples(ctx, cutoff, func(record monitoring.ContainerRecord) {
		if record.Ts > now {
			return
		}
		replica := record.Swarm
		if replica == nil {
			replica = owners[record.ContainerID]
		}
		if replica == nil || replica.NodeID != nodeID || replica.ServiceID == "" || replica.TaskID == "" {
			return
		}
		sample := monitoring.ContainerSample{Ts: record.Ts}
		if json.Unmarshal(record.Data, &sample.Data) != nil || sample.Data == nil {
			return
		}
		bucket := record.Ts / width * width
		if buckets[bucket] == nil {
			buckets[bucket] = make(map[string]swarmTaskSample)
		}
		keepSwarmSample(buckets[bucket], replica, sample)
	}); err != nil {
		return err
	}
	for bucket, samples := range buckets {
		for id, point := range sumSwarmSamples(samples) {
			point.Ts = bucket
			service := swarmService(services, id)
			service.History = append(service.History, point)
		}
	}
	return ctx.Err()
}

func swarmResourceSample(record monitoring.ContainerSample) SwarmResourcePoint {
	point := SwarmResourcePoint{Ts: record.Ts}
	data := record.Data
	if used, cores, ok := docker.ContainerCPUUsage(data); ok && cores > 0 {
		point.CPUCores = used
		point.CPUSamples = 1
	}
	if data.MemoryStats.Limit > 0 || data.MemoryStats.Usage > 0 {
		point.MemoryBytes = docker.ContainerMemoryUsage(data.MemoryStats)
		point.MemorySamples = 1
	}
	return point
}
