package monitor

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
)

// Collector 组合主机与 Docker 监控，统一配置快照、历史清理及启停。
type Collector struct {
	hostMonitor
	dockerMonitor

	dataDir  string
	interval time.Duration

	mu      sync.Mutex
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	stopped bool
}

// NewCollector 注入原始 Docker 来源及可选主机用量消费者，回调在 Start 前固定。
func NewCollector(dockerRaw *docker.DockerService, onHost func(cpuPercent, memoryPercent, diskPercent float64)) *Collector {
	return NewCollectorWithConfig(config.Current(), dockerRaw, onHost)
}

// NewCollectorWithConfig 使用装配方选定的快照创建采集器。
func NewCollectorWithConfig(cfg *config.Snapshot, dockerRaw *docker.DockerService, onHost func(cpuPercent, memoryPercent, diskPercent float64)) *Collector {
	dataDir := filepath.Join(cfg.Server.RootDirectory, "monitor")
	return &Collector{
		hostMonitor:   newHostMonitor(dataDir, onHost),
		dockerMonitor: newDockerMonitor(dataDir, dockerRaw),
		dataDir:       dataDir,
		interval:      time.Duration(cfg.Monitor.Interval) * time.Second,
	}
}

// Start 使用构造时的配置快照启动采集；Stop 后必须创建新实例。
func (c *Collector) Start(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil || c.stopped {
		return
	}
	ctx, c.cancel = context.WithCancel(ctx)
	c.hostMonitor.start(ctx, c.interval)
	c.dockerMonitor.start(ctx, c.interval)
	c.wg.Go(func() { RunHistoryCleanup(ctx, c.dataDir, HostPrefix, ContainerPrefix) })
}

// Stop 停止采集协程并关闭存储。
func (c *Collector) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return
	}
	c.stopped = true
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	c.hostMonitor.wg.Wait()
	c.dockerMonitor.wg.Wait()
	c.wg.Wait()
	c.host.Close()
	c.ctr.Close()
}
