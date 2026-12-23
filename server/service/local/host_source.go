package local

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/rehiy/libgo/gpu"
	"github.com/rehiy/libgo/psutil"
	"github.com/shirou/gopsutil/v3/disk"
)

// HostStats 是一次本机读取的原始快照，不包含监控窗口或展示过滤。
type HostStats struct {
	System           *psutil.DetailStat
	DiskIO           map[string]disk.IOCountersStat
	GPU              []*gpu.DeviceStat
	GoMemory         *psutil.GoMemoryStat
	Version          string
	NumCPU           int
	NumGoroutine     int
	Time             time.Time
	MountDirectories map[string]bool
}

// HostStatsRead 保留可获取的原始数据；可选设备读取失败不影响其他字段。
func HostStatsRead(ctx context.Context) (*HostStats, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	detail, err := psutil.DetailContext(ctx, false, 0)
	if err != nil {
		return nil, err
	}
	mounts := make(map[string]bool, len(detail.DiskPartition))
	for _, partition := range detail.DiskPartition {
		if _, ok := mounts[partition.Mountpoint]; ok {
			continue
		}
		info, err := os.Stat(partition.Mountpoint)
		mounts[partition.Mountpoint] = err == nil && info.IsDir()
	}
	ioCounters, _ := disk.IOCountersWithContext(ctx)
	goMemory := psutil.GoMemory()
	version, numCPU, numGoroutine := runtime.Version(), runtime.NumCPU(), runtime.NumGoroutine()
	now := time.Now()
	devices, _ := gpu.GetGPUStats(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &HostStats{
		System: detail, DiskIO: ioCounters, GPU: devices, GoMemory: goMemory,
		Version: version, NumCPU: numCPU, NumGoroutine: numGoroutine,
		Time: now, MountDirectories: mounts,
	}, nil
}
