package metrics

import (
	"context"
	"time"

	"isrvd/pkgs/prometheus"
	"isrvd/server/service/docker"
	"isrvd/server/service/monitor"
)

// HostSamples 提供最近的本机采样。
type HostSamples interface {
	LatestHostSample(context.Context) (*monitor.HostSample, error)
}

// ContainerSamples 提供最近的容器采样。
type ContainerSamples interface {
	SavedContainerSamples(context.Context, time.Time) ([]monitor.ContainerSample, error)
}

// HostMetricsText 直接将最后保存的主机样本渲染为指标文本。
func HostMetricsText(ctx context.Context, source HostSamples) ([]byte, error) {
	sample, err := source.LatestHostSample(ctx)
	if err != nil || sample == nil {
		return nil, err
	}
	var w prometheus.Writer
	w.Write("gauge", "isrvd_host_last_collect_timestamp_seconds", "Unix time of the last saved host record.", prometheus.Row{Value: float64(sample.Ts)})
	return append(w.Bytes(), sample.Data.MetricsText()...), nil
}

// ContainersMetricsText 从各容器最后保存的样本渲染指标，不访问 Docker。
func ContainersMetricsText(ctx context.Context, source ContainerSamples) ([]byte, error) {
	samples, err := source.SavedContainerSamples(ctx, time.Now())
	if err != nil {
		return nil, err
	}
	return docker.ContainerMetricsText(ctx, samples)
}
