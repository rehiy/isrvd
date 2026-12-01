package monitor

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
	"isrvd/server/internal/monitoring"
)

// Collector 管理主机和容器采集任务及历史存储的生命周期。
type Collector struct {
	dataDir  string
	docker   *docker.DockerService
	host     *monitoring.HistoryStore
	ctr      *monitoring.HistoryStore
	index    *recordIndex
	interval time.Duration

	hostHealth, containerHealth collectionHealth

	mu      sync.Mutex
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	stopped bool
}

// NewCollector 创建采集器。dockerRaw 由调用方注入，为 nil 时跳过容器数据采集。
func NewCollector(dockerRaw *docker.DockerService) *Collector {
	cfg := config.Current()
	dataDir := filepath.Join(cfg.Server.RootDirectory, "monitor")
	return &Collector{
		dataDir:  dataDir,
		docker:   dockerRaw,
		host:     monitoring.NewHistoryStore(dataDir, HostPrefix),
		ctr:      monitoring.NewHistoryStore(dataDir, ContainerPrefix),
		index:    newRecordIndex(),
		interval: time.Duration(cfg.Monitor.Interval) * time.Second,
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
	if c.interval > 0 {
		if c.host != nil {
			c.wg.Go(func() { monitoring.RunSampler(ctx, c.interval, c.collectHost) })
		}
		if c.docker != nil {
			c.wg.Go(func() { monitoring.RunSampler(ctx, c.interval, c.collectContainers) })
		}
	}
	c.wg.Go(func() { monitoring.RunHistoryCleanup(ctx, c.dataDir, HostPrefix, ContainerPrefix) })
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
	c.wg.Wait()
	c.host.Close()
	c.ctr.Close()
}
