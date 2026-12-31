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
	// hostRealtimeCacheTTL 是实时数据的复用时间。
	hostRealtimeCacheTTL = 2 * time.Second
	// hostSampleTimeout 是单次本机采样的超时。
	hostSampleTimeout = 5 * time.Second
)

// hostInflight 是一次进行中的采样，供并发请求共用结果。
type hostInflight struct {
	done   chan struct{}
	record *Record
}

// hostMonitor 采集本机用量并保存历史。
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

// newHostMonitor 创建主机监控，onHost 接收每次采样的资源使用率。
func newHostMonitor(dir string, onHost func(cpuPercent, memoryPercent, diskPercent float64)) hostMonitor {
	return hostMonitor{host: NewHistoryStore(dir, HostPrefix), onHost: onHost}
}

// start 启动主机定时采样，间隔为 0 时不启动。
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

// collectNow 返回实时主机数据，短时缓存并合并并发请求。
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

// runInflight 执行一次共享采样并唤醒等待者，发起方取消不影响其他等待者。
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

// storeLatest 更新实时数据缓存。
func (m *hostMonitor) storeLatest(record *Record) {
	if record == nil {
		return
	}
	m.sampleMu.Lock()
	m.latest = cloneRecord(record)
	m.latestAt = time.Now()
	m.sampleMu.Unlock()
}

// collectHost 定时采集主机数据、发布使用率并保存历史。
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

// collectHostRecord 采集一次主机数据，不写入历史。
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

// cloneRecord 深拷贝监控记录。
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
