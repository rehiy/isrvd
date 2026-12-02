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

func NewResourceConverter(source *LocalTaskSource, now, since int64) *ResourceConverter {
	c := &ResourceConverter{
		nodeID: source.NodeID, now: now, since: since, width: max(60, (since+119)/120),
		owners: make(map[string]*docker.SwarmTaskIdentity), running: make(map[string]*docker.SwarmTaskIdentity),
		latest: make(map[string]swarmTaskSample), buckets: make(map[int64]map[string]swarmTaskSample),
	}
	for _, ct := range source.Containers {
		identity := docker.SwarmTaskIdentityFromLabels(ct.Labels)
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

func (c *ResourceConverter) NeedsLatest() bool { return len(c.running) > 0 }

func (c *ResourceConverter) AddLatest(record svcDocker.ContainerSample) {
	if record.Data == nil {
		return
	}
	if replica := c.running[record.ContainerID]; replica != nil {
		if record.Swarm == nil || *record.Swarm == *replica {
			keepSwarmSample(c.latest, replica, record)
		}
	}
}

func (c *ResourceConverter) AddHistory(record svcDocker.ContainerSample) {
	if record.Data == nil {
		return
	}
	replica := c.historyTask(record.Ts, record.ContainerID, record.Swarm)
	if replica == nil {
		return
	}
	bucket := record.Ts / c.width * c.width
	if c.buckets[bucket] == nil {
		c.buckets[bucket] = make(map[string]swarmTaskSample)
	}
	keepSwarmSample(c.buckets[bucket], replica, record)
}

// MatchesHistory 判断已保存的记录是否属于本节点可用于汇总的任务。
func (c *ResourceConverter) MatchesHistory(ts int64, containerID string, task *docker.SwarmTaskIdentity) bool {
	return c.historyTask(ts, containerID, task) != nil
}

func (c *ResourceConverter) historyTask(ts int64, containerID string, task *docker.SwarmTaskIdentity) *docker.SwarmTaskIdentity {
	if c.since <= 0 || ts < c.now-c.since || ts > c.now {
		return nil
	}
	if task == nil {
		task = c.owners[containerID]
	}
	if task == nil || task.NodeID != c.nodeID || task.ServiceID == "" || task.TaskID == "" {
		return nil
	}
	return task
}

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

func keepSwarmSample(samples map[string]swarmTaskSample, replica *docker.SwarmTaskIdentity, record svcDocker.ContainerSample) {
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
