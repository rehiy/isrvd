package local

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/rehiy/libgo/gpu"
	"github.com/rehiy/libgo/psutil"
)

// DiskIOStat 硬盘 IO 统计
type DiskIOStat struct {
	Name       string `json:"name"`       // 磁盘设备名
	ReadBytes  uint64 `json:"readBytes"`  // 累计读取字节数
	WriteBytes uint64 `json:"writeBytes"` // 累计写入字节数
	ReadCount  uint64 `json:"readCount"`  // 累计读取次数
	WriteCount uint64 `json:"writeCount"` // 累计写入次数
}

// GoRuntimeStat Go 运行态统计
type GoRuntimeStat struct {
	Version      string `json:"version"`      // Go 版本
	NumCPU       int    `json:"numCPU"`       // 可用 CPU 核数
	NumGoroutine int    `json:"numGoroutine"` // 当前 goroutine 数
	*psutil.GoMemoryStat
}

// SystemGPU 系统统计接口使用的 GPU 响应结构
// index 仅用于展示排序；deviceKey 用于稳定标识设备
// deviceKey 优先使用 PCI 地址，无法获取时退化为 vendor/name/index 组合
// 这样前端图表与列表 key 不会因过滤顺序变化而漂移
type SystemGPU struct {
	Index       int     `json:"index"`       // GPU 索引
	DeviceKey   string  `json:"deviceKey"`   // 设备标识
	Name        string  `json:"name"`        // GPU 名称
	Vendor      string  `json:"vendor"`      // 厂商
	MemoryUsed  uint64  `json:"memoryUsed"`  // 已用显存（字节）
	MemoryTotal uint64  `json:"memoryTotal"` // 总显存（字节）
	Utilization float64 `json:"utilization"` // GPU 利用率（0-100）
	Temperature int     `json:"temperature"` // 温度（℃）
	PowerUsage  float64 `json:"powerUsage"`  // 功耗（W）
	FanSpeed    int     `json:"fanSpeed"`    // 风扇转速（%）
}

// HostStat 主机监控采集数据
type HostStat struct {
	System   *psutil.DetailStat `json:"system"`   // 系统资源明细（CPU/内存/磁盘等）
	Time     string             `json:"time"`     // 系统当前本地时间
	Timezone string             `json:"timezone"` // 系统当前时区
	DiskIO   []*DiskIOStat      `json:"diskIO"`   // 各磁盘 IO 统计
	GPU      []*SystemGPU       `json:"gpu"`      // GPU 统计列表
	Go       *GoRuntimeStat     `json:"go"`       // Go 运行态统计
}

// UsagePercentages 返回主机使用率，缺失字段为 -1，不触发虚假的恢复。
func (stat *HostStat) UsagePercentages() (cpu, memory, disk float64) {
	cpu, memory, disk = -1, -1, -1
	if stat == nil || stat.System == nil {
		return
	}
	sys := stat.System
	disk = resourcePercent(sys.DiskUsed, sys.DiskTotal)
	if summary := sys.SummaryStat; summary != nil {
		cpu = hostCPUPercent(summary.CpuPercent)
		memory = resourcePercent(summary.MemoryUsed, summary.MemoryTotal)
	}
	return
}

// ConvertHostStats 转换原始主机快照，不执行系统读取或修改来源数据。
func ConvertHostStats(raw *HostStats) *HostStat {
	if raw == nil || raw.System == nil {
		return nil
	}
	detail := *raw.System
	detail.DiskPartition, detail.DiskTotal, detail.DiskUsed = filterDiskPartitions(detail.DiskPartition, raw.MountDirectories)
	diskIO := make([]*DiskIOStat, 0, len(raw.DiskIO))

	for name, counter := range raw.DiskIO {
		if isVirtualBlock(name) {
			continue
		}

		diskIO = append(diskIO, &DiskIOStat{
			Name:       name,
			ReadBytes:  counter.ReadBytes,
			WriteBytes: counter.WriteBytes,
			ReadCount:  counter.ReadCount,
			WriteCount: counter.WriteCount,
		})
	}

	goStat := &GoRuntimeStat{
		Version:      raw.Version,
		NumCPU:       raw.NumCPU,
		NumGoroutine: raw.NumGoroutine,
		GoMemoryStat: raw.GoMemory,
	}

	return &HostStat{
		System:   &detail,
		Time:     raw.Time.Format("2006-01-02 15:04:05"),
		Timezone: formatTimezone(raw.Time),
		DiskIO:   diskIO,
		GPU:      buildSystemGPUs(raw.GPU),
		Go:       goStat,
	}
}

// buildSystemGPUs 转换 GPU 统计数据，并附加稳定的设备标识。
func buildSystemGPUs(deviceStats []*gpu.DeviceStat) []*SystemGPU {
	if len(deviceStats) == 0 {
		return nil
	}

	systemGPUs := make([]*SystemGPU, 0, len(deviceStats))
	for i, stat := range deviceStats {
		systemGPUs = append(systemGPUs, &SystemGPU{
			Index:       i,
			DeviceKey:   buildGPUDeviceKey(stat.Vendor, stat.Address, stat.Name, i),
			Name:        stat.Name,
			Vendor:      stat.Vendor,
			MemoryUsed:  stat.MemoryUsed,
			MemoryTotal: stat.MemoryTotal,
			Utilization: stat.Utilization,
			Temperature: stat.Temperature,
			PowerUsage:  stat.PowerUsage,
			FanSpeed:    stat.FanSpeed,
		})
	}
	return systemGPUs
}

// ─── 辅助函数 ───

// hostCPUPercent 返回各核心使用率的平均值，没有样本时为 -1。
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

// resourcePercent 计算使用率，总量为 0 时返回 -1。
func resourcePercent(used, total uint64) float64 {
	if total == 0 {
		return -1
	}
	return float64(used) / float64(total) * 100
}

// formatTimezone 格式化时区名称与 UTC 偏移。
func formatTimezone(t time.Time) string {
	name, offset := t.Zone()
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	hours := offset / 3600
	minutes := (offset % 3600) / 60
	utcOffset := fmt.Sprintf("UTC%s%02d:%02d", sign, hours, minutes)
	if name == "" || name == "UTC" || name == utcOffset {
		return utcOffset
	}
	return fmt.Sprintf("%s %s", name, utcOffset)
}

// 非物理存储的块设备名前缀（虚拟、只读镜像、可移动介质）
// 注意：dm-/md 等逻辑卷、软 RAID 承载真实数据，不在此列
var virtualBlockPrefixes = []string{
	"loop", // loop 设备（snap、镜像挂载）
	"ram",  // 内存盘
	"zram", // 压缩内存盘
	"sr",   // 光驱
	"fd",   // 软驱
}

// isVirtualBlock 判断设备（/dev/xxx 或 xxx）是否为非物理存储块设备
func isVirtualBlock(device string) bool {
	name := filepath.Base(device)
	for _, prefix := range virtualBlockPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// isMountExcluded 判断挂载是否不应作为存储展示。
// 虚拟文件系统（tmpfs/overlay/proc/cgroup/fuse/nfs 等 nodev 类型）已由
// psutil 依据内核 /proc/filesystems 过滤，这里只处理其余情形：
//  1. 底层是虚拟块设备（loop/ram/sr 等）
//  2. 挂载点不是目录（如容器内单文件 bind mount：/etc/hosts、/etc/resolv.conf）
func isMountExcluded(device, mountpoint string, directories map[string]bool) bool {
	return isVirtualBlock(device) || !directories[mountpoint]
}

// filterDiskPartitions 过滤磁盘分区，去除虚拟挂载和重复分区，
// 同步返回过滤后的 diskTotal 和 diskUsed 汇总值
func filterDiskPartitions(partitions []psutil.DiskPartition, directories map[string]bool) (result []psutil.DiskPartition, diskTotal, diskUsed uint64) {
	type bestEntry struct {
		partition psutil.DiskPartition
		mpLen     int
	}
	best := make(map[string]*bestEntry)

	for _, dp := range partitions {
		if isMountExcluded(dp.Device, dp.Mountpoint, directories) {
			continue
		}

		// 同一设备保留挂载路径最短的分区（通常是根挂载点）
		key := fmt.Sprintf("%s:%d", dp.Device, dp.Total)
		if b, ok := best[key]; !ok || len(dp.Mountpoint) < b.mpLen {
			best[key] = &bestEntry{partition: dp, mpLen: len(dp.Mountpoint)}
		}
	}

	// 汇总并构建结果
	result = make([]psutil.DiskPartition, 0, len(best))
	for _, b := range best {
		result = append(result, b.partition)
		diskTotal += b.partition.Total
		diskUsed += b.partition.Used
	}
	return
}

// buildGPUDeviceKey 优先用总线地址生成设备标识，缺失时使用名称与序号。
func buildGPUDeviceKey(vendor, address, name string, index int) string {
	address = strings.TrimSpace(strings.ToLower(address))
	if address != "" {
		return vendor + ":" + address
	}

	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		name = "gpu"
	}
	name = strings.NewReplacer(" ", "-", "/", "-", "\\", "-", ":", "-", ".", "-", "\"", "", "'", "").Replace(name)
	for strings.Contains(name, "--") {
		name = strings.ReplaceAll(name, "--", "-")
	}
	name = strings.Trim(name, "-")
	return fmt.Sprintf("%s:%s:%d", vendor, name, index)
}
