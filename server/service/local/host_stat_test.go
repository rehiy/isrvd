package local

import (
	"reflect"
	"testing"
	"time"

	"github.com/rehiy/libgo/gpu"
	"github.com/rehiy/libgo/psutil"
	"github.com/shirou/gopsutil/v3/disk"
)

func TestHostConversionUsesOnlyRawSnapshot(t *testing.T) {
	partitions := []psutil.DiskPartition{
		{Device: "/dev/sda1", Mountpoint: "/snapshot-only/root", Total: 100, Used: 30},
		{Device: "/dev/sda1", Mountpoint: "/snapshot-only/bind", Total: 100, Used: 30},
		{Device: "/dev/loop0", Mountpoint: "/snapshot-only/loop", Total: 10, Used: 10},
		{Device: "/dev/sdb1", Mountpoint: "/snapshot-only/missing", Total: 200, Used: 50},
	}
	system := &psutil.DetailStat{DiskPartition: partitions, DiskTotal: 410, DiskUsed: 120}
	raw := &HostStats{
		System: system,
		DiskIO: map[string]disk.IOCountersStat{
			"sda": {ReadBytes: 12, WriteBytes: 20}, "loop0": {ReadBytes: 5},
		},
		GPU:      []*gpu.DeviceStat{{Address: "0000:01:00.0", Name: "GPU", Vendor: "amd", MemoryUsed: 8, MemoryTotal: 16, Utilization: 25, Temperature: -1, PowerUsage: -1, FanSpeed: -1}},
		GoMemory: &psutil.GoMemoryStat{}, Version: "fixture", NumCPU: 8, NumGoroutine: 4,
		Time:             time.Date(2026, 12, 1, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*3600)),
		MountDirectories: map[string]bool{"/snapshot-only/root": true, "/snapshot-only/bind": true, "/snapshot-only/loop": true},
	}
	stat := ConvertHostStats(raw)
	if stat == nil || stat.System == system || len(stat.System.DiskPartition) != 1 || stat.System.DiskTotal != 100 || stat.System.DiskUsed != 30 {
		t.Fatalf("unexpected disk conversion: %+v", stat)
	}
	if system.DiskTotal != 410 || system.DiskUsed != 120 || !reflect.DeepEqual(system.DiskPartition, partitions) {
		t.Fatal("conversion changed raw snapshot")
	}
	if len(stat.DiskIO) != 1 || stat.DiskIO[0].Name != "sda" || stat.DiskIO[0].ReadBytes != 12 {
		t.Fatalf("disk IO conversion: %+v", stat.DiskIO)
	}
	if stat.Time != "2026-12-01 12:00:00" || stat.Timezone != "UTC+8 UTC+08:00" || stat.Go.Version != "fixture" || stat.Go.NumGoroutine != 4 || stat.Go.GoMemoryStat != raw.GoMemory {
		t.Fatalf("snapshot runtime/time changed: %+v", stat)
	}
	device := stat.GPU[0]
	if device.DeviceKey != "amd:0000:01:00.0" || device.MemoryUsed != 8 || device.Utilization != 25 || device.Temperature != -1 || device.FanSpeed != -1 {
		t.Fatalf("GPU conversion: %+v", device)
	}
	if ConvertHostStats(nil) != nil || ConvertHostStats(&HostStats{}) != nil {
		t.Fatal("missing raw data must not produce a host sample")
	}
	if buildSystemGPUs(nil) != nil {
		t.Fatal("missing GPU must preserve the existing null response")
	}
}
