package monitor

import (
	"context"
	"testing"
)

func TestHostStatCollectNowBranches(t *testing.T) {
	c := &Collector{}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if got := c.HostStatCollectNow(canceled); got != nil {
		t.Fatalf("canceled collection = %+v", got)
	}
	record := c.HostStatCollectNow(context.Background())
	if record == nil || record.Ts == 0 || len(record.Data) == 0 {
		t.Fatalf("host stats record = %+v", record)
	}
}
