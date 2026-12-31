package monitor

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/docker"
)

// dockerMonitor 采集容器用量并保存历史。
type dockerMonitor struct {
	docker         *docker.DockerService
	ctr            *HistoryStore
	index          *containerSampleIndex
	containerState collectionState
	wg             sync.WaitGroup
}

// newDockerMonitor 创建容器监控，dockerRaw 为 nil 时不采集。
func newDockerMonitor(dir string, dockerRaw *docker.DockerService) dockerMonitor {
	return dockerMonitor{
		docker: dockerRaw,
		ctr:    NewHistoryStore(dir, ContainerPrefix),
		index:  newContainerSampleIndex(),
	}
}

// start 启动容器定时采样，间隔为 0 或 Docker 不可用时不启动。
func (m *dockerMonitor) start(ctx context.Context, interval time.Duration) {
	if interval > 0 && m.docker != nil {
		m.wg.Go(func() { RunSampler(ctx, interval, m.collectContainers) })
	}
}

// Docker 远端或单个容器无响应时，限制每次请求的等待时间。
const containerSampleTimeout = 5 * time.Second

// ContainerStatCollectNow 实时采集指定容器数据，不写入文件
func (c *dockerMonitor) ContainerStatCollectNow(ctx context.Context, id string) *Record {
	if c.docker == nil {
		return nil
	}
	stats, err := c.docker.ContainerStats(ctx, id)
	if err != nil {
		return nil
	}
	raw, err := json.Marshal(stats)
	if err != nil {
		return nil
	}
	return &Record{Ts: time.Now().Unix(), Data: raw}
}

// collectContainers 采集运行中容器的统计数据并保存。
func (c *dockerMonitor) collectContainers(ctx context.Context) {
	listCtx, cancel := context.WithTimeout(ctx, containerSampleTimeout)
	containers, err := c.docker.ContainerList(listCtx, false)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			logman.Warn("monitor: list containers failed", "error", err)
		}
		c.containerState.complete(ctx, "failed")
		return
	}
	if len(containers) == 0 {
		c.containerState.complete(ctx, "no_data")
		return
	}
	// 每个采样完成后立即保存并释放名额，慢容器只占用自己的并发名额。
	const parallelSamples = 4
	slots := make(chan struct{}, parallelSamples)
	var wg sync.WaitGroup
	var succeeded atomic.Int64
	for _, ct := range containers {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			sampleCtx, cancel := context.WithTimeout(ctx, containerSampleTimeout)
			record := c.ContainerStatCollectNow(sampleCtx, ct.ID)
			cancel()
			if record != nil {
				record.ContainerID = ct.ID
				record.Swarm = docker.SwarmTaskFromLabels(ct.Labels)
				succeeded.Add(1)
				c.containerState.persist(ctx, c.ctr, record)
			}
		})
	}
	wg.Wait()
	switch succeeded.Load() {
	case 0:
		c.containerState.complete(ctx, "failed")
	case int64(len(containers)):
		c.containerState.complete(ctx, "ready")
	default:
		c.containerState.complete(ctx, "partial")
	}
}
