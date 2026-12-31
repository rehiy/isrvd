package monitor

import (
	"context"
	"time"

	"isrvd/server/service/caddy"
)

// caddyPrefix 是历史文件名前缀。
const caddyPrefix = "caddy"

// CaddyMonitorResult 是 Caddy 监控查询结果。
type CaddyMonitorResult struct {
	Configured    bool                  `json:"configured"`
	Interval      int                   `json:"interval"`
	State         string                `json:"state"`
	StorageState  string                `json:"storageState"`
	LastAttemptAt int64                 `json:"lastAttemptAt"`
	Stale         bool                  `json:"stale"`
	Latest        *caddy.MonitorRecord  `json:"latest,omitempty"`
	Records       []caddy.MonitorRecord `json:"records"`
	From          int64                 `json:"from"`
	To            int64                 `json:"to"`
	BucketSeconds int64                 `json:"bucketSeconds"`
}

// storedCaddyMonitorRecord 是落盘记录，附带来源地址以排除更换网关前的数据。
type storedCaddyMonitorRecord struct {
	Target string `json:"target"`
	caddy.MonitorRecord
}

// CaddyMonitor 采集并查询 Caddy 监控历史。
type CaddyMonitor struct {
	*GatewaySampler[caddy.MonitorRecord]
}

// NewCaddyMonitor 创建 Caddy 指标采集器，限制样本间隔不超过 maxGap。
func NewCaddyMonitor(dir, url string, interval int) *CaddyMonitor {
	converter := caddy.NewMonitorConverter(time.Duration(max(SampleMaxAge(interval), 60)) * time.Second)
	return &CaddyMonitor{NewGatewaySampler(dir, caddyPrefix, url, interval, caddy.ScrapeMetrics, converter.Sample, converter.Reset,
		func(target string, record caddy.MonitorRecord) any {
			return storedCaddyMonitorRecord{Target: target, MonitorRecord: record}
		})}
}

// Inspect 读取 Caddy 最新样本或历史。
func (m *CaddyMonitor) Inspect(ctx context.Context, since int64) (*CaddyMonitorResult, error) {
	if m == nil {
		return nil, ErrUnavailable
	}
	result, err := m.Result(ctx, since)
	return (*CaddyMonitorResult)(result), err
}
