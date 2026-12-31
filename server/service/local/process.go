// Package local 提供本机管理能力（进程查看与终止等）。
package local

import (
	"cmp"
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rehiy/libgo/gpu"
	"github.com/shirou/gopsutil/v3/process"
	"golang.org/x/sync/singleflight"
)

// ErrProtectedProcess 受保护的进程不允许终止
var ErrProtectedProcess = errors.New("该进程受保护，不允许终止")

// gpuProcessCacheTTL GPU 占用缓存时长
// 采集需要遍历 /proc 或调用 nvidia-smi，缓存可避免每次轮询都重复执行
const gpuProcessCacheTTL = 2 * time.Second

// gpuProcessCache 短暂缓存进程的显存占用，避免频繁调用外部命令。
var gpuProcessCache = struct {
	sync.Mutex
	at     time.Time
	values map[int32]*gpu.ProcessStat
}{}

// processMetricSamples 保存各进程上一次的累计值，用于计算速率。
var processMetricSamples = struct {
	sync.Mutex
	values map[int32]processMetricSample
}{
	values: make(map[int32]processMetricSample),
}

// processMetricSample 是一个进程某一时刻的累计用量。
type processMetricSample struct {
	createTime   int64
	cpuSeconds   float64
	readBytes    uint64
	writeBytes   uint64
	cpuCollected bool
	ioCollected  bool
	sampledAt    time.Time
}

// ProcessInfo 进程信息
type ProcessInfo struct {
	PID            int32    `json:"pid"`                      // 进程 ID
	PPID           int32    `json:"ppid"`                     // 父进程 ID
	Name           string   `json:"name"`                     // 进程名
	Username       string   `json:"username"`                 // 运行用户
	Status         string   `json:"status"`                   // 运行状态
	CPUMillis      uint64   `json:"cpuMillis"`                // 累计 CPU 时间（毫秒）
	CPUPercent     *float64 `json:"cpuPercent,omitempty"`     // CPU 占用（%，相邻采样区间均值，可超过 100）
	MemoryPercent  float32  `json:"memoryPercent"`            // 内存占用（%）
	MemoryRSS      uint64   `json:"memoryRss"`                // 常驻内存（字节）
	IOReadBPS      *uint64  `json:"ioReadBps,omitempty"`      // 磁盘读取速率（字节/秒），首次采样或不可用时省略
	IOWriteBPS     *uint64  `json:"ioWriteBps,omitempty"`     // 磁盘写入速率（字节/秒），首次采样或不可用时省略
	GPUMemory      uint64   `json:"gpuMemoryBytes,omitempty"` // GPU 显存占用（字节），未使用 GPU 时省略
	GPUUtilization *float64 `json:"gpuUtilization,omitempty"` // GPU 利用率（%），首次采样或不可用时省略
	GPUDevices     []string `json:"gpuDevices,omitempty"`     // 占用的 GPU 设备标识
	CreateTime     int64    `json:"createTime"`               // 启动时间（Unix 毫秒）
	Cmdline        string   `json:"cmdline,omitempty"`        // 完整命令行
	cpuSeconds     float64  // 本轮累计 CPU 时间（秒），仅用于计算速率
	cpuCollected   bool     // 本轮是否成功采集 CPU 时间
	ioReadBytes    uint64   // 本轮累计读取字节，仅用于计算速率
	ioWriteBytes   uint64   // 本轮累计写入字节，仅用于计算速率
	ioCollected    bool     // 本轮是否成功采集 I/O 计数
}

// processScans 合并同时发起的进程扫描。
var processScans singleflight.Group

// ProcessList 合并同时到达的只读请求，避免重复遍历和更新同一份速率基线。
// 只共用进行中的采集，不缓存已完成的结果。调用方不得修改返回的快照。
func ProcessList(ctx context.Context) ([]*ProcessInfo, error) {
	for ctx.Err() == nil {
		done := processScans.DoChan("local", func() (any, error) {
			return collectProcesses(ctx)
		})
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case result := <-done:
			if result.Err == nil {
				return result.Val.([]*ProcessInfo), nil
			}
			// 发起者离开页面后，仍在等待的请求可重新发起采集。
			if !result.Shared || (!errors.Is(result.Err, context.Canceled) && !errors.Is(result.Err, context.DeadlineExceeded)) {
				return nil, result.Err
			}
		}
	}
	return nil, ctx.Err()
}

// ProcessKill 终止进程；force 为 true 时发送 SIGKILL，否则发送 SIGTERM
func ProcessKill(pid int32, force bool) error {
	// 保护 init 进程与 isrvd 自身，避免系统崩溃或面板自杀
	if pid <= 1 || pid == int32(os.Getpid()) {
		return ErrProtectedProcess
	}

	proc, err := process.NewProcess(pid)
	if err != nil {
		return err
	}

	if force {
		err = proc.Kill()
	} else {
		err = proc.Terminate()
	}
	if err == nil {
		processScans.Forget("local")
	}
	return err
}

// ─── 辅助函数 ───

// collectProcesses 并发读取全部进程信息。
func collectProcesses(ctx context.Context) ([]*ProcessInfo, error) {
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}

	list := make([]*ProcessInfo, len(procs))
	var next atomic.Uint64
	var wg sync.WaitGroup
	for range min(len(procs), runtime.NumCPU()*4) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(procs) {
					return
				}
				list[i] = collect(procs[i])
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	applyProcessRates(list, time.Now())
	applyGPUUsage(ctx, list)

	slices.SortFunc(list, func(a, b *ProcessInfo) int {
		return cmp.Or(cmp.Compare(b.MemoryRSS, a.MemoryRSS), cmp.Compare(a.PID, b.PID))
	})

	return list, nil
}

// collect 采集单个进程的字段；任一字段失败时降级为零值，而不是丢弃整个进程
func collect(proc *process.Process) *ProcessInfo {
	info := &ProcessInfo{PID: proc.Pid}

	if ppid, err := proc.Ppid(); err == nil {
		info.PPID = ppid
	}
	if name, err := proc.Name(); err == nil {
		info.Name = name
	}
	if username, err := proc.Username(); err == nil {
		info.Username = username
	}
	if status, err := proc.Status(); err == nil && len(status) > 0 {
		info.Status = status[0]
	}
	if ts, err := proc.CreateTime(); err == nil {
		info.CreateTime = ts
	}
	if percent, err := proc.MemoryPercent(); err == nil {
		info.MemoryPercent = percent
	}
	if mem, err := proc.MemoryInfo(); err == nil && mem != nil {
		info.MemoryRSS = mem.RSS
	}
	if ioCounters, err := proc.IOCounters(); err == nil && ioCounters != nil {
		info.ioReadBytes = ioCounters.ReadBytes
		info.ioWriteBytes = ioCounters.WriteBytes
		info.ioCollected = true
	}
	if cmdline, err := proc.Cmdline(); err == nil {
		info.Cmdline = cmdline
	}

	if times, err := proc.Times(); err == nil && times != nil {
		info.cpuSeconds = times.User + times.System
		info.CPUMillis = uint64(info.cpuSeconds * 1000)
		info.cpuCollected = true
	}

	return info
}

// applyProcessRates 用相邻两次采样计算 CPU 与 I/O 速率；PID 复用或计数回退时不返回速率。
func applyProcessRates(list []*ProcessInfo, now time.Time) {
	processMetricSamples.Lock()
	defer processMetricSamples.Unlock()

	next := make(map[int32]processMetricSample, len(list))
	for _, info := range list {
		if !info.cpuCollected && !info.ioCollected {
			continue
		}

		previous, sameProcess := processMetricSamples.values[info.PID]
		sameProcess = sameProcess && info.CreateTime > 0 && previous.createTime == info.CreateTime
		if sameProcess && info.cpuCollected && previous.cpuCollected {
			if cpuPercent, ok := cpuRate(previous.cpuSeconds, info.cpuSeconds, now.Sub(previous.sampledAt)); ok {
				info.CPUPercent = &cpuPercent
			}
		}
		if sameProcess && info.ioCollected && previous.ioCollected {
			if readBPS, ok := ioRate(previous.readBytes, info.ioReadBytes, now.Sub(previous.sampledAt)); ok {
				info.IOReadBPS = &readBPS
			}
			if writeBPS, ok := ioRate(previous.writeBytes, info.ioWriteBytes, now.Sub(previous.sampledAt)); ok {
				info.IOWriteBPS = &writeBPS
			}
		}

		next[info.PID] = processMetricSample{
			createTime:   info.CreateTime,
			cpuSeconds:   info.cpuSeconds,
			readBytes:    info.ioReadBytes,
			writeBytes:   info.ioWriteBytes,
			cpuCollected: info.cpuCollected,
			ioCollected:  info.ioCollected,
			sampledAt:    now,
		}
	}
	processMetricSamples.values = next
}

// applyGPUUsage 为使用 GPU 的进程填充显存占用与利用率
func applyGPUUsage(ctx context.Context, list []*ProcessInfo) {
	stats := gpuProcessStats(ctx)
	if len(stats) == 0 {
		return
	}

	for _, info := range list {
		stat, exists := stats[info.PID]
		if !exists {
			continue
		}
		info.GPUMemory = stat.MemoryUsed
		info.GPUDevices = stat.Devices
		if stat.Utilization >= 0 {
			utilization := stat.Utilization
			info.GPUUtilization = &utilization
		}
	}
}

// gpuProcessStats 采集进程级 GPU 占用，并在缓存期内复用结果
func gpuProcessStats(ctx context.Context) map[int32]*gpu.ProcessStat {
	gpuProcessCache.Lock()
	defer gpuProcessCache.Unlock()

	if gpuProcessCache.values != nil && time.Since(gpuProcessCache.at) < gpuProcessCacheTTL {
		return gpuProcessCache.values
	}

	values := make(map[int32]*gpu.ProcessStat)
	if stats, err := gpu.GetProcessStats(ctx); err == nil {
		for _, stat := range stats {
			values[stat.PID] = stat
		}
	}

	// 采集失败同样写入空结果，避免缓存期内反复重试
	gpuProcessCache.at = time.Now()
	gpuProcessCache.values = values

	return values
}

// cpuRate 由累计 CPU 时间差计算使用率，计数回退时返回 false。
func cpuRate(previous, current float64, elapsed time.Duration) (float64, bool) {
	if current < previous || elapsed <= 0 {
		return 0, false
	}
	return (current - previous) / elapsed.Seconds() * 100, true
}

// ioRate 由累计字节差计算每秒速率，计数回退时返回 false。
func ioRate(previous, current uint64, elapsed time.Duration) (uint64, bool) {
	if current < previous || elapsed <= 0 {
		return 0, false
	}
	return uint64(float64(current-previous) / elapsed.Seconds()), true
}
