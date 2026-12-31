package swarm

import (
	"cmp"
	"slices"

	"isrvd/pkgs/docker"
	svcDocker "isrvd/server/service/docker"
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

// ResourceConverter 只归并输入样本，不读取 Docker 或历史文件。
type ResourceConverter struct {
	nodeID            string
	now, since, width int64
	owners, running   map[string]*docker.SwarmTaskIdentity
	latest            map[string]swarmTaskSample
	buckets           map[int64]map[string]swarmTaskSample
}

// NewResourceConverter 基于本节点当前任务容器构建资源转换器，now/since 定义历史时间窗口（秒）。
func NewResourceConverter(source *LocalTaskSource, now, since int64) *ResourceConverter {
	c := &ResourceConverter{
		nodeID: source.NodeID, now: now, since: since, width: max(60, (since+119)/120),
		owners: make(map[string]*docker.SwarmTaskIdentity), running: make(map[string]*docker.SwarmTaskIdentity),
		latest: make(map[string]swarmTaskSample), buckets: make(map[int64]map[string]swarmTaskSample),
	}
	for _, ct := range source.Containers {
		identity := docker.SwarmTaskFromLabels(ct.Labels)
		if identity == nil || identity.NodeID != c.nodeID {
			continue
		}
		c.owners[ct.ID] = identity
		if ct.State == "running" {
			c.running[ct.ID] = identity
		}
	}
	return c
}

// NeedsLatest 判断本节点是否存在运行中的任务，决定是否仍需采集实时样本。
func (c *ResourceConverter) NeedsLatest() bool { return len(c.running) > 0 }

// LatestSampleAdd 归并一条实时容器样本，仅接受当前运行且任务身份匹配的记录。
func (c *ResourceConverter) LatestSampleAdd(record svcDocker.ContainerSample) {
	if record.Data == nil {
		return
	}
	if replica := c.running[record.ContainerID]; replica != nil {
		if record.Swarm == nil || *record.Swarm == *replica {
			keepSwarmSample(c.latest, replica, record)
		}
	}
}

// MayMatchHistory 用已保存的节点 ID 或当前容器标签预筛选历史记录。
func (c *ResourceConverter) MayMatchHistory(containerID, swarmNodeID string) bool {
	if swarmNodeID != "" {
		return swarmNodeID == c.nodeID
	}
	return c.owners[containerID] != nil
}

// HistorySampleAdd 将时间窗口内的历史容器样本按时间桶归并到对应服务。
func (c *ResourceConverter) HistorySampleAdd(record svcDocker.ContainerSample) {
	if c.since <= 0 || record.Ts < c.now-c.since || record.Ts > c.now || record.Data == nil {
		return
	}
	replica := record.Swarm
	if replica == nil {
		replica = c.owners[record.ContainerID]
	}
	if replica == nil || replica.NodeID != c.nodeID || replica.ServiceID == "" || replica.TaskID == "" {
		return
	}
	bucket := record.Ts / c.width * c.width
	if c.buckets[bucket] == nil {
		c.buckets[bucket] = make(map[string]swarmTaskSample)
	}
	keepSwarmSample(c.buckets[bucket], replica, record)
}

// Result 输出按服务聚合的最新值与按时间升序排列的历史序列。
func (c *ResourceConverter) Result() *SwarmResourcesResult {
	result := &SwarmResourcesResult{NodeID: c.nodeID, Services: []SwarmServiceResources{}}
	services := make(map[string]*SwarmServiceResources)
	for id, point := range sumSwarmSamples(c.latest) {
		swarmService(services, id).Latest = point
	}
	for bucket, samples := range c.buckets {
		for id, point := range sumSwarmSamples(samples) {
			point.Ts = bucket
			service := swarmService(services, id)
			service.History = append(service.History, point)
		}
	}
	for _, service := range services {
		slices.SortFunc(service.History, func(a, b SwarmResourcePoint) int { return cmp.Compare(a.Ts, b.Ts) })
		result.Services = append(result.Services, *service)
	}
	slices.SortFunc(result.Services, func(a, b SwarmServiceResources) int { return cmp.Compare(a.ID, b.ID) })
	return result
}

// ─── 辅助函数 ───

// swarmService 返回服务的资源条目，缺失时创建。
func swarmService(services map[string]*SwarmServiceResources, id string) *SwarmServiceResources {
	service := services[id]
	if service == nil {
		service = &SwarmServiceResources{ID: id, History: []SwarmResourcePoint{}}
		services[id] = service
	}
	return service
}

// swarmTaskSample 是一个任务在某一时刻的资源用量。
type swarmTaskSample struct {
	serviceID string
	point     SwarmResourcePoint
}

// keepSwarmSample 保留每个任务的最新样本。
func keepSwarmSample(samples map[string]swarmTaskSample, replica *docker.SwarmTaskIdentity, record svcDocker.ContainerSample) {
	if record.Ts >= samples[replica.TaskID].point.Ts {
		samples[replica.TaskID] = swarmTaskSample{serviceID: replica.ServiceID, point: swarmResourceSample(record)}
	}
}

// sumSwarmSamples 按服务汇总任务样本，仅统计有效的 CPU 与内存数据。
func sumSwarmSamples(samples map[string]swarmTaskSample) map[string]SwarmResourcePoint {
	totals := make(map[string]SwarmResourcePoint)
	for taskID, sample := range samples {
		total, point := totals[sample.serviceID], sample.point
		if point.CPUSamples != 0 {
			total.CPUCores += point.CPUCores
			total.CPUTasks = append(total.CPUTasks, taskID)
			total.CPUSamples++
		}
		if point.MemorySamples != 0 {
			total.MemoryBytes += point.MemoryBytes
			total.MemoryTasks = append(total.MemoryTasks, taskID)
			total.MemorySamples++
		}
		total.Ts = max(total.Ts, point.Ts)
		totals[sample.serviceID] = total
	}
	for _, point := range totals {
		slices.Sort(point.CPUTasks)
		slices.Sort(point.MemoryTasks)
	}
	return totals
}

// swarmResourceSample 将容器样本转换为资源点，样本计数标记对应数据是否有效。
func swarmResourceSample(record svcDocker.ContainerSample) SwarmResourcePoint {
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
