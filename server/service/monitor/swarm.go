package monitor

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/rehiy/libgo/jsonl"

	"isrvd/pkgs/docker"
)

// SwarmReplica 保存采样时的任务身份，容器更新或删除后仍可归到原服务。
type SwarmReplica struct {
	ServiceID string `json:"serviceID"`
	TaskID    string `json:"taskID"`
	NodeID    string `json:"nodeID"`
}

func swarmReplica(labels map[string]string) *SwarmReplica {
	replica := SwarmReplica{
		ServiceID: labels["com.docker.swarm.service.id"],
		TaskID:    labels["com.docker.swarm.task.id"],
		NodeID:    labels["com.docker.swarm.node.id"],
	}
	if replica.ServiceID == "" || replica.TaskID == "" || replica.NodeID == "" {
		return nil
	}
	return &replica
}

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

// SwarmResources 只读已有容器采样，按服务 ID 汇总，支持 Worker。
func (c *Collector) SwarmResources(ctx context.Context, since int64) (*SwarmResourcesResult, error) {
	if c == nil || c.docker == nil || c.ctr == nil || c.index == nil {
		return nil, ErrMonitorUnavailable
	}
	info, err := c.docker.Info(ctx)
	if err != nil {
		return nil, err
	}
	result := &SwarmResourcesResult{NodeID: info.Swarm.NodeID, Services: []SwarmServiceResources{}}
	if result.NodeID == "" {
		return result, nil
	}
	containers, err := c.docker.ContainerList(ctx, since > 0, `{"label":["com.docker.swarm.service.id"]}`)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]*SwarmReplica)
	running := make(map[string]*SwarmReplica)
	for _, ct := range containers {
		replica := swarmReplica(ct.Labels)
		if replica == nil || replica.NodeID != result.NodeID {
			continue
		}
		owners[ct.ID] = replica
		if ct.State == "running" {
			running[ct.ID] = replica
		}
	}

	services := make(map[string]*SwarmServiceResources)
	now := time.Now().Unix()
	if c.interval > 0 && len(running) > 0 {
		latest, err := c.index.read(ctx, c.ctr)
		if err != nil {
			return nil, err
		}
		cutoff := now - max(int64(3*c.interval/time.Second), 60)
		samples := make(map[string]swarmTaskSample)
		for _, record := range latest {
			if replica := running[record.ContainerID]; replica != nil && record.Ts >= cutoff && record.Ts <= now {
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
		if err := readSwarmResourceHistory(ctx, c.ctr, owners, services, result.NodeID, now, since); err != nil {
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

func keepSwarmSample(samples map[string]swarmTaskSample, replica *SwarmReplica, record statsRecord) {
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

func readSwarmResourceHistory(ctx context.Context, store *jsonl.Store, owners map[string]*SwarmReplica, services map[string]*SwarmServiceResources, nodeID string, now, since int64) error {
	// 每个任务每个 Unix 时间桶只保留最新的样本。旧记录按仍可查到的容器标签归档。
	width := max(60, (since+119)/120)
	cutoff := now - since
	buckets := make(map[int64]map[string]swarmTaskSample)
	var cursor jsonl.Cursor
	if err := cursor.ScanSince(ctx, store, cutoff, "ts", nil, func(line []byte) bool {
		var record Record
		if json.Unmarshal(line, &record) != nil || record.Ts < cutoff || record.Ts > now {
			return true
		}
		replica := record.Swarm
		if replica == nil {
			replica = owners[record.ContainerID]
		}
		if replica == nil || replica.NodeID != nodeID || replica.ServiceID == "" || replica.TaskID == "" {
			return true
		}
		sample := statsRecord{Ts: record.Ts}
		if json.Unmarshal(record.Data, &sample.Data) != nil || sample.Data == nil {
			return true
		}
		bucket := record.Ts / width * width
		if buckets[bucket] == nil {
			buckets[bucket] = make(map[string]swarmTaskSample)
		}
		keepSwarmSample(buckets[bucket], replica, sample)
		return true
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

func swarmResourceSample(record statsRecord) SwarmResourcePoint {
	point := SwarmResourcePoint{Ts: record.Ts}
	data := record.Data
	cpu, previous := data.CPUStats, data.PreCPUStats
	cores := cpu.OnlineCPUs
	if cores == 0 {
		cores = uint32(len(cpu.CPUUsage.PercpuUsage))
	}
	if cores > 0 && previous.SystemUsage > 0 && cpu.SystemUsage > previous.SystemUsage && cpu.CPUUsage.TotalUsage >= previous.CPUUsage.TotalUsage {
		point.CPUCores = float64(cpu.CPUUsage.TotalUsage-previous.CPUUsage.TotalUsage) * float64(cores) / float64(cpu.SystemUsage-previous.SystemUsage)
		point.CPUSamples = 1
	}
	if data.MemoryStats.Limit > 0 || data.MemoryStats.Usage > 0 {
		point.MemoryBytes = docker.ContainerMemoryUsage(data.MemoryStats)
		point.MemorySamples = 1
	}
	return point
}
