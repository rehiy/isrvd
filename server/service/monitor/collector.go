package monitor

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
)

// Collector 管理本代监控来源、采集任务和历史存储的生命周期。
type Collector struct {
	dataDir  string
	docker   *docker.DockerService
	host     *historyStore
	ctr      *historyStore
	index    *recordIndex
	apisix   *apisixMonitor
	caddy    *caddyMonitor
	interval time.Duration

	hostHealth, containerHealth collectionHealth

	mu      sync.Mutex
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	stopped bool
}

// NewCollector 创建采集器。dockerRaw 由调用方注入，为 nil 时跳过容器数据采集。
func NewCollector(dockerRaw *docker.DockerService, apisixURL, caddyURL string) *Collector {
	cfg := config.Current()
	dataDir := filepath.Join(cfg.Server.RootDirectory, "monitor")
	return &Collector{
		dataDir:  dataDir,
		docker:   dockerRaw,
		host:     newHistoryStore(dataDir, HostPrefix),
		ctr:      newHistoryStore(dataDir, ContainerPrefix),
		index:    newRecordIndex(),
		interval: time.Duration(cfg.Monitor.Interval) * time.Second,
		apisix:   newApisixMonitor(dataDir, apisixURL, cfg.Monitor.Interval),
		caddy:    newCaddyMonitor(dataDir, caddyURL, cfg.Monitor.Interval),
	}
}

// GatewaySources 返回当前采集器已配置的网关指标来源。
func (c *Collector) GatewaySources() (apisix, caddy bool) {
	if c == nil {
		return false, false
	}
	return c.apisix != nil && c.apisix.url != "", c.caddy != nil && c.caddy.url != ""
}

// Start 使用构造时的配置快照启动采集；Stop 后必须创建新实例。
func (c *Collector) Start(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil || c.stopped {
		return
	}
	ctx, c.cancel = context.WithCancel(ctx)
	if c.apisix != nil && c.apisix.url != "" {
		c.wg.Go(func() {
			c.apisix.restore(ctx)
			runSampler(ctx, c.interval, c.apisix.collect)
		})
	}
	if c.caddy != nil && c.caddy.url != "" {
		c.wg.Go(func() {
			c.caddy.restore(ctx)
			runSampler(ctx, c.interval, c.caddy.collect)
		})
	}
	if c.interval > 0 {
		if c.host != nil {
			c.wg.Go(func() { runSampler(ctx, c.interval, c.collectHost) })
		}
		if c.docker != nil {
			c.wg.Go(func() { runSampler(ctx, c.interval, c.collectContainers) })
		}
	}
	c.wg.Go(func() { c.cleanHistory(ctx) })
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
	c.host.close()
	c.ctr.close()
	if c.apisix != nil {
		c.apisix.store.close()
	}
	if c.caddy != nil {
		c.caddy.store.close()
	}
}

func (c *Collector) cleanHistory(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	cleanOldFiles(c.dataDir)
	timer := time.NewTimer(time.Until(nextCleanup(time.Now())))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			cleanOldFiles(c.dataDir)
			timer.Reset(time.Until(nextCleanup(time.Now())))
		}
	}
}

// ─── 辅助函数 ───

func runSampler(ctx context.Context, interval time.Duration, sample func(context.Context)) {
	if interval <= 0 || ctx.Err() != nil {
		return
	}
	sample(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() == nil {
				sample(ctx)
			}
		}
	}
}

// nextCleanup 每天 00:05 清理，给日期轮转保留 5 分钟余量。
func nextCleanup(now time.Time) time.Time {
	year, month, day := now.Date()
	next := time.Date(year, month, day, 0, 5, 0, 0, now.Location())
	if !next.After(now) {
		next = time.Date(year, month, day+1, 0, 5, 0, 0, now.Location())
	}
	return next
}
