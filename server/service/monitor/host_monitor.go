package monitor

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"isrvd/server/service/local"
)

const (
	hostRealtimeCacheTTL = 2 * time.Second
	hostSampleTimeout    = 5 * time.Second
)

type hostInflight struct {
	done   chan struct{}
	record *Record
}

type hostMonitor struct {
	host      *HistoryStore
	onHost    func(cpuPercent, memoryPercent, diskPercent float64)
	hostState collectionState
	wg        sync.WaitGroup

	sampleMu     sync.Mutex
	latest       *Record
	latestAt     time.Time
	inflight     *hostInflight
	readHostStat func(context.Context) (*Record, error)
}

func newHostMonitor(dir string, onHost func(cpuPercent, memoryPercent, diskPercent float64)) hostMonitor {
	return hostMonitor{host: NewHistoryStore(dir, HostPrefix), onHost: onHost}
}

func (m *hostMonitor) start(ctx context.Context, interval time.Duration) {
	if interval > 0 && m.host != nil {
		m.wg.Go(func() { RunSampler(ctx, interval, m.collectHost) })
	}
}

// HostStatCollectNow 实时采集主机数据，不写入文件；短时间内复用最新样本并合并并发采集。
func (c *Collector) HostStatCollectNow(ctx context.Context) *Record {
	if ctx.Err() != nil {
		return nil
	}
	return c.hostMonitor.collectNow(ctx)
}

func (m *hostMonitor) collectNow(ctx context.Context) *Record {
	m.sampleMu.Lock()
	if m.latest != nil && time.Since(m.latestAt) < hostRealtimeCacheTTL {
		record := cloneRecord(m.latest)
		m.sampleMu.Unlock()
		return record
	}
	call := m.inflight
	if call == nil {
		call = &hostInflight{done: make(chan struct{})}
		m.inflight = call
		read := m.readHostStat
		if read == nil {
			read = collectHostRecord
		}
		go m.runInflight(ctx, call, read)
	}
	m.sampleMu.Unlock()

	select {
	case <-call.done:
		return cloneRecord(call.record)
	case <-ctx.Done():
		return nil
	}
}

func (m *hostMonitor) runInflight(parent context.Context, call *hostInflight, read func(context.Context) (*Record, error)) {
	defer close(call.done)

	sampleCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), hostSampleTimeout)
	record, err := read(sampleCtx)
	cancel()

	m.sampleMu.Lock()
	if err == nil && record != nil {
		call.record = cloneRecord(record)
		m.latest = cloneRecord(record)
		m.latestAt = time.Now()
	}
	if m.inflight == call {
		m.inflight = nil
	}
	m.sampleMu.Unlock()
}

func (m *hostMonitor) storeLatest(record *Record) {
	if record == nil {
		return
	}
	m.sampleMu.Lock()
	m.latest = cloneRecord(record)
	m.latestAt = time.Now()
	m.sampleMu.Unlock()
}

func (c *hostMonitor) collectHost(ctx context.Context) {
	snapshot, err := local.HostStatsRead(ctx)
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
	record := &Record{Ts: time.Now().Unix(), Data: raw}
	c.storeLatest(record)
	c.hostState.persist(ctx, c.host, record)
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

// ─── 辅助函数 ───

func collectHostRecord(ctx context.Context) (*Record, error) {
	snapshot, err := local.HostStatsRead(ctx)
	if err != nil {
		return nil, err
	}
	data := local.ConvertHostStats(snapshot)
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return &Record{Ts: time.Now().Unix(), Data: raw}, nil
}

func cloneRecord(record *Record) *Record {
	if record == nil {
		return nil
	}
	copied := *record
	copied.Data = slices.Clone(record.Data)
	if record.Swarm != nil {
		swarm := *record.Swarm
		copied.Swarm = &swarm
	}
	return &copied
}
