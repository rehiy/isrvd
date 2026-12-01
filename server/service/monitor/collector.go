package monitor

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rehiy/libgo/jsonl"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/docker"
	"isrvd/server/config"
	"isrvd/server/service/notify"
)

// Record 通用监控记录（一行 NDJSON）
// Data 为原始 JSON，存储时不感知具体数据结构
type Record struct {
	Ts          int64           `json:"ts"`                     // 采集时间戳（Unix 秒）
	Data        json.RawMessage `json:"data"`                   // 原始监控数据（主机或容器）
	ContainerID string          `json:"container_id,omitempty"` // 仅容器监控有值
	Swarm       *SwarmReplica   `json:"swarm,omitempty"`        // Swarm 容器采样时的任务身份
}

// Collector 后台监控采集器，负责定时采集和文件存储
type Collector struct {
	dataDir  string
	docker   *docker.DockerService // 保留初始化时的实例，实时查询不读取重载中的全局指针
	host     *jsonl.Store          // 主机监控数据
	ctr      *jsonl.Store          // 容器监控数据
	index    *recordIndex
	apisix   *apisixMonitor
	caddy    *caddyMonitor
	interval time.Duration
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	stopped  bool
}

// NewCollector 创建采集器。dockerRaw 由调用方注入，为 nil 时跳过容器数据采集。
func NewCollector(dockerRaw *docker.DockerService, apisixURL, caddyURL string) *Collector {
	cfg := config.Current()
	dataDir := filepath.Join(cfg.Server.RootDirectory, "monitor")
	return &Collector{
		dataDir:  dataDir,
		docker:   dockerRaw,
		host:     openStore(dataDir, HostPrefix),
		ctr:      openStore(dataDir, ContainerPrefix),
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
	if c.cancel != nil || c.stopped {
		return
	}
	interval := c.interval
	ctx, c.cancel = context.WithCancel(ctx)
	if c.apisix != nil && c.apisix.url != "" {
		c.wg.Go(func() {
			c.apisix.restore(ctx)
			if interval <= 0 || ctx.Err() != nil {
				return
			}
			c.apisix.collect(ctx)
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					c.apisix.collect(ctx)
				}
			}
		})
	}
	if c.caddy != nil && c.caddy.url != "" {
		c.wg.Go(func() {
			c.caddy.restore(ctx)
			if interval <= 0 || ctx.Err() != nil {
				return
			}
			c.caddy.collect(ctx)
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					c.caddy.collect(ctx)
				}
			}
		})
	}

	c.wg.Go(func() {
		if ctx.Err() != nil {
			return
		}
		CleanOldFiles(c.dataDir)
		cleanTimer := time.NewTimer(time.Until(nextMidnight()))
		defer cleanTimer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-cleanTimer.C:
				CleanOldFiles(c.dataDir)
				cleanTimer.Reset(time.Until(nextMidnight()))
			}
		}
	})
	if interval > 0 {
		c.wg.Go(func() {
			c.collect(ctx)
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					c.collect(ctx)
				}
			}
		})
	}
}

// Stop 停止采集协程并刷盘关闭存储
func (c *Collector) Stop() {
	if c.stopped {
		return
	}
	c.stopped = true
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	c.wg.Wait()
	if c.apisix != nil && c.apisix.store != nil {
		c.apisix.store.close()
	}
	if c.caddy != nil && c.caddy.store != nil {
		c.caddy.store.close()
	}
	closeStore(c.host)
	closeStore(c.ctr)
}

// CollectHostStatNow 实时采集主机数据，不写入文件
func (c *Collector) CollectHostStatNow(ctx context.Context) *Record {
	data := CollectHostStat(ctx)
	raw, err := json.Marshal(data)
	if err != nil {
		return nil
	}
	return &Record{Ts: time.Now().Unix(), Data: raw}
}

// CollectContainerStatNow 实时采集指定容器数据，不写入文件
func (c *Collector) CollectContainerStatNow(ctx context.Context, id string) *Record {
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

// Latest 返回主机或指定容器最后保存的记录，不触发采集。
func (c *Collector) Latest(containerID string) (*Record, error) {
	if c == nil {
		return nil, ErrMonitorUnavailable
	}
	if containerID == "" {
		return readLatest(c.host, "")
	}
	return readLatest(c.ctr, containerID)
}

// History 查询最近 sinceSeconds 秒的历史监控记录；containerID 为空时查询主机
func (c *Collector) History(ctx context.Context, containerID string, sinceSeconds int64) ([]Record, error) {
	if containerID == "" {
		return readHistory(ctx, c.host, sinceSeconds, jsonl.StrEq("container_id", ""))
	}
	if len(containerID) >= 64 {
		return readHistory(ctx, c.ctr, sinceSeconds, jsonl.StrEq("container_id", containerID))
	}
	var fullID string
	if c.ctr != nil {
		var cursor jsonl.Cursor
		ambiguous := false
		err := cursor.ScanSince(ctx, c.ctr, historyCutoff(time.Now()), "ts", nil, func(line []byte) bool {
			var record Record
			if json.Unmarshal(line, &record) == nil && strings.HasPrefix(record.ContainerID, containerID) &&
				len(record.Data) > 0 && string(record.Data) != "null" {
				ambiguous = fullID != "" && fullID != record.ContainerID
				fullID = record.ContainerID
			}
			return !ambiguous
		})
		if err != nil {
			return nil, err
		}
		if ambiguous {
			return nil, errors.New("容器 ID 不明确")
		}
	}
	if fullID == "" {
		return nil, ctx.Err()
	}
	return readHistory(ctx, c.ctr, sinceSeconds, jsonl.StrEq("container_id", fullID))
}

// HistoryByName 显式查询同名容器历次重建的历史，先核对当前实例名称。
func (c *Collector) HistoryByName(ctx context.Context, id, name string, sinceSeconds int64) ([]Record, error) {
	if c == nil || c.docker == nil {
		return nil, ErrMonitorUnavailable
	}
	current, err := c.docker.ContainerInspect(ctx, id)
	if err != nil {
		return nil, err
	}
	name = strings.TrimPrefix(name, "/")
	if current.ContainerJSONBase == nil || name == "" || strings.TrimPrefix(current.Name, "/") != name {
		return nil, errors.New("容器名称与 ID 不匹配")
	}
	return readContainerNameSince(ctx, c.ctr, name, sinceSeconds)
}

// collect 执行一次采集
func (c *Collector) collect(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	// ── 主机数据 ──
	stat := CollectHostStat(ctx)
	if ctx.Err() != nil {
		return
	}
	if raw, err := json.Marshal(stat); err == nil {
		appendRecord(c.host, &Record{Ts: time.Now().Unix(), Data: raw})
		c.checkAlert(stat)
	}

	// ── 容器数据 ──
	if c.docker == nil {
		return
	}
	containers, err := c.docker.ContainerList(ctx, false)
	if err != nil {
		logman.Warn("monitor: list containers failed", "error", err)
		return
	}
	const containerBatchSize = 4
	for batch := range slices.Chunk(containers, containerBatchSize) {
		if ctx.Err() != nil {
			return
		}
		var wg sync.WaitGroup
		records := make([]*Record, len(batch))
		for i, ct := range batch {
			wg.Go(func() {
				if record := c.CollectContainerStatNow(ctx, ct.ID); record != nil {
					record.ContainerID = ct.ID
					record.Swarm = swarmReplica(ct.Labels)
					records[i] = record
				}
			})
		}
		wg.Wait()
		// JSONL 游标按时间读取，每批按样本时间顺序写入。
		records = slices.DeleteFunc(records, func(record *Record) bool { return record == nil })
		slices.SortStableFunc(records, func(a, b *Record) int { return cmp.Compare(a.Ts, b.Ts) })
		for _, record := range records {
			appendRecord(c.ctr, record)
		}
	}
}

// checkAlert 将采集数据换算为使用率后交给告警规则检查。
func (c *Collector) checkAlert(stat *HostStat) {
	if stat == nil || stat.System == nil || stat.System.MemoryTotal == 0 {
		return
	}
	sys := stat.System
	cpu := 0.0
	for _, value := range sys.CpuPercent {
		cpu += value
	}
	if len(sys.CpuPercent) > 0 {
		cpu /= float64(len(sys.CpuPercent))
	}
	notify.CheckHost(&notify.HostUsage{
		CPUPercent:    cpu,
		MemoryPercent: float64(sys.MemoryUsed) / float64(sys.MemoryTotal) * 100,
		DiskPercent:   float64(sys.DiskUsed) / float64(sys.DiskTotal) * 100,
	})
}

// ─── 辅助函数 ───

// nextMidnight 返回下一个凌晨 00:05 的时间（留 5 分钟余量避免边界问题）
func nextMidnight() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day()+1, 0, 5, 0, 0, now.Location())
}
