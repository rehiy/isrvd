package metrics

import (
	"context"
	"encoding/json"
	"isrvd/pkgs/prometheus"
	dockerSvc "isrvd/server/service/docker"
	"isrvd/server/service/local"
	"isrvd/server/service/monitor"
	"time"
)

// HostMetricsText 直接将最后保存的主机记录渲染为指标文本。
func HostMetricsText(ctx context.Context, c *monitor.Collector) ([]byte, error) {
	record, err := c.LatestHostRecord(ctx)
	if err != nil || record == nil {
		return nil, err
	}
	var stat local.HostStat
	if err := json.Unmarshal(record.Data, &stat); err != nil {
		return nil, err
	}
	var w prometheus.Writer
	w.Write("gauge", "isrvd_host_last_collect_timestamp_seconds", "Unix time of the last saved host record.", prometheus.Row{Value: float64(record.Ts)})
	return append(w.Bytes(), stat.MetricsText()...), nil
}

// ContainersMetricsText 从各容器最后保存的记录渲染指标，不访问 Docker。
func ContainersMetricsText(ctx context.Context, c *monitor.Collector) ([]byte, error) {
	records, err := c.LatestContainerRecords(ctx, time.Now())
	if err != nil {
		return nil, err
	}
	return dockerSvc.ContainerMetricsText(ctx, records)
}
