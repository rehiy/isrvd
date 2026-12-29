package local

import (
	"context"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rehiy/libgo/gpu"
	"github.com/rehiy/libgo/psutil"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/process"
)

func sampleHostStat() *HostStat {
	return &HostStat{
		System: &psutil.DetailStat{
			SummaryStat: &psutil.SummaryStat{
				Uptime: 120, CpuPercent: []float64{10, 20, 30}, MemoryTotal: 1000, MemoryUsed: 250,
			},
			SwapTotal: 200, SwapUsed: 50,
			DiskPartition: []psutil.DiskPartition{{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4", Total: 500, Used: 100}},
			NetInterface:  []psutil.NetInterface{{Name: "eth0", BytesRecv: 42, BytesSent: 84}},
		},
		DiskIO: []*DiskIOStat{{Name: "sda", ReadBytes: 10, WriteBytes: 20}, nil},
		GPU:    []*SystemGPU{{Index: 0, DeviceKey: "nvidia:0000:01:00.0", Name: "RTX", Utilization: 42, MemoryUsed: 100, MemoryTotal: 200, Temperature: 60}},
		Go:     &GoRuntimeStat{NumGoroutine: 7, GoMemoryStat: &psutil.GoMemoryStat{HeapAlloc: 4096}},
	}
}

func TestHostStatUsagePercentagesAndMetricsText(t *testing.T) {
	var nilStat *HostStat
	if cpu, memory, diskPercent := nilStat.UsagePercentages(); cpu != -1 || memory != -1 || diskPercent != -1 {
		t.Fatalf("nil stat = %v, %v, %v", cpu, memory, diskPercent)
	}
	if nilStat.MetricsText() != nil {
		t.Fatal("nil stat rendered metrics")
	}
	if cpu, memory, diskPercent := (&HostStat{}).UsagePercentages(); cpu != -1 || memory != -1 || diskPercent != -1 {
		t.Fatalf("empty stat = %v, %v, %v", cpu, memory, diskPercent)
	}
	stat := sampleHostStat()
	cpu, memory, diskPercent := stat.UsagePercentages()
	if cpu != 20 || memory != 25 || diskPercent != -1 {
		t.Fatalf("UsagePercentages = %v, %v, %v", cpu, memory, diskPercent)
	}
	stat.System.DiskUsed, stat.System.DiskTotal = 25, 100
	if _, _, diskPercent := stat.UsagePercentages(); diskPercent != 25 {
		t.Fatalf("disk percent = %v", diskPercent)
	}
	metrics := string(stat.MetricsText())
	for _, want := range []string{
		"isrvd_host_uptime_seconds", "isrvd_host_cpu_usage_percent", "isrvd_host_memory_total_bytes",
		"isrvd_host_swap_total_bytes", `isrvd_host_filesystem_size_bytes{device="/dev/sda1"`,
		"isrvd_host_network_receive_bytes_total", "isrvd_host_disk_read_bytes_total",
		"isrvd_host_gpu_utilization_percent", "isrvd_host_gpu_temperature_celsius",
		"isrvd_go_goroutines", "isrvd_go_memory_alloc_bytes",
	} {
		if !strings.Contains(metrics, want) {
			t.Fatalf("metrics missing %q: %s", want, metrics)
		}
	}
	if hostCPUPercent(nil) != -1 || hostCPUPercent([]float64{10, 20}) != 15 {
		t.Fatal("hostCPUPercent mismatch")
	}
	if resourcePercent(1, 0) != -1 || resourcePercent(1, 4) != 25 {
		t.Fatal("resourcePercent mismatch")
	}
}

func TestHostStatsReadAndConversion(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := HostStatsRead(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read = %v", err)
	}
	raw, err := HostStatsRead(context.Background())
	if err != nil || raw == nil || raw.System == nil || raw.Version == "" || raw.NumCPU == 0 {
		t.Fatalf("HostStatsRead = %+v, %v", raw, err)
	}
	if ConvertHostStats(nil) != nil || ConvertHostStats(&HostStats{}) != nil {
		t.Fatal("incomplete snapshot converted")
	}
	raw.DiskIO = map[string]disk.IOCountersStat{
		"loop0": {ReadBytes: 1}, "sda": {ReadBytes: 10, WriteBytes: 20, ReadCount: 2, WriteCount: 3},
	}
	raw.MountDirectories = map[string]bool{"/": true, "/data": true}
	raw.System.DiskPartition = []psutil.DiskPartition{
		{Device: "/dev/sda1", Mountpoint: "/data", Fstype: "ext4", Total: 100, Used: 20},
		{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4", Total: 100, Used: 20},
		{Device: "/dev/loop0", Mountpoint: "/snap", Fstype: "squashfs", Total: 10, Used: 1},
		{Device: "/dev/sdb1", Mountpoint: "/etc/hosts", Fstype: "ext4", Total: 50, Used: 5},
	}
	raw.GPU = []*gpu.DeviceStat{
		{Vendor: "nvidia", Address: "0000:01:00.0", Name: "RTX", Utilization: 40, MemoryUsed: 100, MemoryTotal: 200, Temperature: 55},
		{Vendor: "amd", Name: "Radeon RX 6700 / XT", Utilization: 10},
	}
	stat := ConvertHostStats(raw)
	if stat == nil || stat.Time == "" || stat.Timezone == "" || stat.Go.Version == "" {
		t.Fatalf("conversion = %+v", stat)
	}
	if len(stat.System.DiskPartition) != 1 || stat.System.DiskPartition[0].Mountpoint != "/" || stat.System.DiskTotal != 100 || stat.System.DiskUsed != 20 {
		t.Fatalf("disk filtering = %+v", stat.System)
	}
	if len(stat.DiskIO) != 1 || stat.DiskIO[0].Name != "sda" || stat.DiskIO[0].ReadBytes != 10 {
		t.Fatalf("disk IO filtering = %+v", stat.DiskIO)
	}
	if len(stat.GPU) != 2 || stat.GPU[0].DeviceKey != "nvidia:0000:01:00.0" || stat.GPU[1].DeviceKey != "amd:radeon-rx-6700-xt:1" {
		t.Fatalf("GPU keys = %+v", stat.GPU)
	}
	if buildSystemGPUs(nil) != nil {
		t.Fatal("empty GPU list produced entries")
	}
	for device, want := range map[string]bool{
		"/dev/loop0": true, "ram0": true, "zram1": true, "sr0": true, "fd0": true, "sda1": false, "/dev/nvme0n1": false,
	} {
		if isVirtualBlock(device) != want {
			t.Fatalf("isVirtualBlock(%q) != %v", device, want)
		}
	}
	if !isMountExcluded("/dev/loop0", "/", map[string]bool{"/": true}) || !isMountExcluded("/dev/sda1", "/missing", map[string]bool{}) {
		t.Fatal("mount exclusion mismatch")
	}
	if parts, total, used := filterDiskPartitions(nil, nil); len(parts) != 0 || total != 0 || used != 0 {
		t.Fatalf("empty partitions = %+v, %d, %d", parts, total, used)
	}
	if got := buildGPUDeviceKey("intel", " 0000:02:00.0 ", "Arc", 3); got != "intel:0000:02:00.0" {
		t.Fatalf("address key = %q", got)
	}
	if got := buildGPUDeviceKey("intel", "", "  A/B..C:D'E\"  ", 2); got != "intel:a-b-c-de:2" {
		t.Fatalf("normalized name key = %q", got)
	}
	if got := buildGPUDeviceKey("unknown", "", "  ", 0); got != "unknown:gpu:0" {
		t.Fatalf("fallback key = %q", got)
	}
	if got := formatTimezone(time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("CST", 8*3600))); got != "CST UTC+08:00" {
		t.Fatalf("timezone = %q", got)
	}
	if got := formatTimezone(time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("UTC-03:30", -(3*3600+1800)))); got != "UTC-03:30" {
		t.Fatalf("numeric timezone = %q", got)
	}
}

func TestProcessRatesAndGPUUsage(t *testing.T) {
	processMetricSamples.Lock()
	previous := processMetricSamples.values
	processMetricSamples.values = make(map[int32]processMetricSample)
	processMetricSamples.Unlock()
	t.Cleanup(func() {
		processMetricSamples.Lock()
		processMetricSamples.values = previous
		processMetricSamples.Unlock()
	})
	now := time.Unix(1000, 0)
	first := []*ProcessInfo{{PID: 42, CreateTime: 100, cpuCollected: true, cpuSeconds: 2, ioCollected: true, ioReadBytes: 100, ioWriteBytes: 200}}
	applyProcessRates(first, now)
	if first[0].CPUPercent != nil {
		t.Fatal("first sample produced a CPU rate")
	}
	second := []*ProcessInfo{{PID: 42, CreateTime: 100, cpuCollected: true, cpuSeconds: 2.5, ioCollected: true, ioReadBytes: 200, ioWriteBytes: 400}}
	applyProcessRates(second, now.Add(2*time.Second))
	if second[0].CPUPercent == nil || *second[0].CPUPercent != 25 || second[0].IOReadBPS == nil || *second[0].IOReadBPS != 50 || second[0].IOWriteBPS == nil || *second[0].IOWriteBPS != 100 {
		t.Fatalf("rates = %+v", second[0])
	}
	reused := []*ProcessInfo{{PID: 42, CreateTime: 999, cpuCollected: true, cpuSeconds: 3, ioCollected: true, ioReadBytes: 300, ioWriteBytes: 500}}
	applyProcessRates(reused, now.Add(4*time.Second))
	if reused[0].CPUPercent != nil || reused[0].IOReadBPS != nil {
		t.Fatal("PID reuse produced rates")
	}
	regressed := []*ProcessInfo{{PID: 42, CreateTime: 999, cpuCollected: true, cpuSeconds: 1, ioCollected: true, ioReadBytes: 1, ioWriteBytes: 2}}
	applyProcessRates(regressed, now.Add(6*time.Second))
	if regressed[0].CPUPercent != nil || regressed[0].IOReadBPS != nil {
		t.Fatal("counter regression produced rates")
	}
	applyProcessRates([]*ProcessInfo{{PID: 7}}, now.Add(8*time.Second))
	if _, ok := cpuRate(1, 2, time.Second); !ok {
		t.Fatal("cpuRate rejected a normal sample")
	}
	for _, tt := range []struct {
		previous, current float64
		elapsed           time.Duration
	}{
		{2, 1, time.Second}, {1, 2, 0},
	} {
		if _, ok := cpuRate(tt.previous, tt.current, tt.elapsed); ok {
			t.Fatal("cpuRate accepted an invalid sample")
		}
	}
	if got, ok := ioRate(100, 200, 2*time.Second); !ok || got != 50 {
		t.Fatalf("ioRate = %d, %v", got, ok)
	}
	for _, tt := range []struct {
		previous, current uint64
		elapsed           time.Duration
	}{
		{200, 100, time.Second}, {1, 2, 0},
	} {
		if _, ok := ioRate(tt.previous, tt.current, tt.elapsed); ok {
			t.Fatal("ioRate accepted an invalid sample")
		}
	}
	gpuProcessCache.Lock()
	previousGPU, previousAt := gpuProcessCache.values, gpuProcessCache.at
	gpuProcessCache.values = map[int32]*gpu.ProcessStat{
		42: {PID: 42, MemoryUsed: 512, Utilization: 33, Devices: []string{"gpu0"}},
		43: {PID: 43, MemoryUsed: 256, Utilization: -1},
	}
	gpuProcessCache.at = time.Now()
	gpuProcessCache.Unlock()
	t.Cleanup(func() {
		gpuProcessCache.Lock()
		gpuProcessCache.values, gpuProcessCache.at = previousGPU, previousAt
		gpuProcessCache.Unlock()
	})
	list := []*ProcessInfo{{PID: 42}, {PID: 43}, {PID: 44}}
	applyGPUUsage(context.Background(), list)
	if list[0].GPUMemory != 512 || list[0].GPUUtilization == nil || *list[0].GPUUtilization != 33 || len(list[0].GPUDevices) != 1 {
		t.Fatalf("GPU usage = %+v", list[0])
	}
	if list[1].GPUMemory != 256 || list[1].GPUUtilization != nil {
		t.Fatalf("unknown utilization = %+v", list[1])
	}
	if list[2].GPUMemory != 0 {
		t.Fatal("unrelated process got GPU usage")
	}
	if got := gpuProcessStats(context.Background()); len(got) != 2 {
		t.Fatalf("GPU cache = %+v", got)
	}
	gpuProcessCache.Lock()
	gpuProcessCache.values, gpuProcessCache.at = nil, time.Time{}
	gpuProcessCache.Unlock()
	if got := gpuProcessStats(context.Background()); got == nil {
		t.Fatal("GPU collection did not initialize the cache")
	}
}

func TestProcessListAndKillGuards(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if list, err := ProcessList(canceled); !errors.Is(err, context.Canceled) || list != nil {
		t.Fatalf("canceled scan returned %d processes, %v", len(list), err)
	}

	self, err := process.NewProcess(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	info := collect(self)
	if info == nil || info.PID != int32(os.Getpid()) || info.Name == "" || info.Cmdline == "" {
		t.Fatalf("collect(self) = %+v", info)
	}
	list, err := ProcessList(context.Background())
	if err != nil || len(list) == 0 {
		t.Fatalf("ProcessList = %d processes, %v", len(list), err)
	}
	for i := 1; i < len(list); i++ {
		if list[i-1].MemoryRSS < list[i].MemoryRSS {
			t.Fatal("processes are not sorted by RSS")
		}
	}
	for _, pid := range []int32{0, 1, -1, int32(os.Getpid())} {
		if err := ProcessKill(pid, true); !errors.Is(err, ErrProtectedProcess) {
			t.Fatalf("ProcessKill(%d) = %v", pid, err)
		}
	}
	if err := ProcessKill(math.MaxInt32, false); err == nil {
		t.Fatal("nonexistent process was terminated")
	}
	if err := ProcessKill(math.MaxInt32, true); err == nil {
		t.Fatal("nonexistent process was killed")
	}
}
