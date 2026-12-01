package monitor

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/rehiy/libgo/logman"

	"isrvd/server/service/notify"
)

// CollectHostStatNow 实时采集主机数据，不写入文件
func (c *Collector) CollectHostStatNow(ctx context.Context) *Record {
	if ctx.Err() != nil {
		return nil
	}
	data := CollectHostStat(ctx)
	if ctx.Err() != nil {
		return nil
	}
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

func (c *Collector) collectHost(ctx context.Context) {
	stat := CollectHostStat(ctx)
	if ctx.Err() != nil {
		return
	}
	checkHostAlert(stat)
	if raw, err := json.Marshal(stat); err == nil {
		_ = c.host.append(ctx, &Record{Ts: time.Now().Unix(), Data: raw})
	}
}

// Docker 远端或单个容器无响应时，限制每次请求的等待时间。
const containerSampleTimeout = 5 * time.Second

func (c *Collector) collectContainers(ctx context.Context) {
	listCtx, cancel := context.WithTimeout(ctx, containerSampleTimeout)
	containers, err := c.docker.ContainerList(listCtx, false)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			logman.Warn("monitor: list containers failed", "error", err)
		}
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
				sampleCtx, cancel := context.WithTimeout(ctx, containerSampleTimeout)
				defer cancel()
				if record := c.CollectContainerStatNow(sampleCtx, ct.ID); record != nil {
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
			_ = c.ctr.append(ctx, record)
		}
	}
}

// checkHostAlert 使用可用的主机样本判定告警，缺失值不会触发或恢复规则。
func checkHostAlert(stat *HostStat) {
	if stat == nil || stat.System == nil {
		return
	}
	sys := stat.System
	usage := notify.HostUsage{
		CPUPercent: -1, MemoryPercent: -1,
		DiskPercent: resourcePercent(sys.DiskUsed, sys.DiskTotal),
	}
	if summary := sys.SummaryStat; summary != nil {
		usage.CPUPercent = hostCPUPercent(summary.CpuPercent)
		usage.MemoryPercent = resourcePercent(summary.MemoryUsed, summary.MemoryTotal)
	}
	notify.CheckHost(&usage)
}

func hostCPUPercent(samples []float64) float64 {
	if len(samples) == 0 {
		return -1
	}
	var total float64
	for _, sample := range samples {
		total += sample
	}
	return total / float64(len(samples))
}

func resourcePercent(used, total uint64) float64 {
	if total == 0 {
		return -1
	}
	return float64(used) / float64(total) * 100
}
