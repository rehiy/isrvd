package monitor

import (
	"context"
	"time"

	"isrvd/server/service/apisix"
)

// apisixPrefix 是历史文件名前缀。
const apisixPrefix = "apisix"

// ApisixMonitorResult 是 APISIX 监控查询结果。
type ApisixMonitorResult struct {
	Configured    bool                   `json:"configured"`
	Interval      int                    `json:"interval"`
	State         string                 `json:"state"`
	StorageState  string                 `json:"storageState"`
	LastAttemptAt int64                  `json:"lastAttemptAt"`
	Stale         bool                   `json:"stale"`
	Latest        *apisix.MonitorRecord  `json:"latest,omitempty"`
	Records       []apisix.MonitorRecord `json:"records"`
	From          int64                  `json:"from"`
	To            int64                  `json:"to"`
	BucketSeconds int64                  `json:"bucketSeconds"`
}

// storedApisixMonitorRecord 是落盘记录，附带来源地址以排除更换网关前的数据。
type storedApisixMonitorRecord struct {
	Target string `json:"target"`
	apisix.MonitorRecord
}

// ApisixMonitor 采集并查询 APISIX 监控历史。
type ApisixMonitor struct {
	*GatewaySampler[apisix.MonitorRecord]
}

// NewApisixMonitor 创建 APISIX 指标采集器，限制样本间隔不超过 maxGap。
func NewApisixMonitor(dir, url string, interval int) *ApisixMonitor {
	converter := apisix.NewMonitorConverter(time.Duration(max(SampleMaxAge(interval), 60)) * time.Second)
	return &ApisixMonitor{NewGatewaySampler(dir, apisixPrefix, url, interval, apisix.ScrapeMetrics, converter.Sample, converter.Reset,
		func(target string, record apisix.MonitorRecord) any {
			return storedApisixMonitorRecord{Target: target, MonitorRecord: record}
		})}
}

// Inspect 读取 APISIX 最新样本或历史。
func (m *ApisixMonitor) Inspect(ctx context.Context, since int64) (*ApisixMonitorResult, error) {
	if m == nil {
		return nil, ErrUnavailable
	}
	result, err := m.Result(ctx, since)
	return (*ApisixMonitorResult)(result), err
}
