package monitor

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"isrvd/server/service/local"
)

type hostMonitor struct {
	host      *HistoryStore
	onHost    func(cpuPercent, memoryPercent, diskPercent float64)
	hostState collectionState
	wg        sync.WaitGroup
}

func newHostMonitor(dir string, onHost func(cpuPercent, memoryPercent, diskPercent float64)) hostMonitor {
	return hostMonitor{host: NewHistoryStore(dir, HostPrefix), onHost: onHost}
}

func (m *hostMonitor) start(ctx context.Context, interval time.Duration) {
	if interval > 0 && m.host != nil {
		m.wg.Go(func() { RunSampler(ctx, interval, m.collectHost) })
	}
}

// CollectHostStatNow 实时采集主机数据，不写入文件
func (c *Collector) CollectHostStatNow(ctx context.Context) *Record {
	if ctx.Err() != nil {
		return nil
	}
	snapshot, err := local.ReadHostStats(ctx)
	if err != nil {
		return nil
	}
	data := local.ConvertHostStats(snapshot)
	raw, err := json.Marshal(data)
	if err != nil {
		return nil
	}
	return &Record{Ts: time.Now().Unix(), Data: raw}
}

func (c *hostMonitor) collectHost(ctx context.Context) {
	snapshot, err := local.ReadHostStats(ctx)
	if err != nil {
		c.hostState.complete(ctx, "failed")
		return
	}
	stat := local.ConvertHostStats(snapshot)
	c.publishHostUsage(stat)
	raw, err := json.Marshal(stat)
	if err != nil {
		c.hostState.complete(ctx, "failed")
		return
	}
	c.hostState.persist(ctx, c.host, &Record{Ts: time.Now().Unix(), Data: raw})
	c.hostState.complete(ctx, "ready")
}

// publishHostUsage 只转换样本用量，缺失字段用 -1 表示未知。
func (c *hostMonitor) publishHostUsage(stat *local.HostStat) {
	if c.onHost == nil || stat == nil || stat.System == nil {
		return
	}
	cpu, memory, disk := stat.UsagePercentages()
	c.onHost(cpu, memory, disk)
}
