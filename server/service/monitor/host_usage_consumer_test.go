package monitor

import (
	"reflect"
	"testing"

	"github.com/rehiy/libgo/psutil"

	"isrvd/server/service/local"
)

func TestHostUsageConsumerPreservesUnknownAndPercentages(t *testing.T) {
	var usages [][3]float64
	collector := &Collector{hostMonitor: hostMonitor{onHost: func(cpu, memory, disk float64) {
		usages = append(usages, [3]float64{cpu, memory, disk})
	}}}
	collector.publishHostUsage(nil)
	collector.publishHostUsage(&local.HostStat{})
	collector.publishHostUsage(&local.HostStat{System: &psutil.DetailStat{}})
	collector.publishHostUsage(&local.HostStat{System: &psutil.DetailStat{
		SummaryStat: &psutil.SummaryStat{CpuPercent: []float64{20, 40}, MemoryUsed: 25, MemoryTotal: 100},
		DiskUsed:    50, DiskTotal: 200,
	}})
	if !reflect.DeepEqual(usages, [][3]float64{{-1, -1, -1}, {30, 25, 25}}) {
		t.Fatalf("unexpected usage consumer values: %v", usages)
	}
	(&Collector{}).publishHostUsage(&local.HostStat{System: &psutil.DetailStat{}})
}
