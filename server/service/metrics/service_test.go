package metrics

import (
	"testing"

	"isrvd/server/service/monitor"
)

func TestStatusPublishesCollectionIndependentlyOfScrapable(t *testing.T) {
	svc := NewService(false, func() (monitor.CollectionStatus, monitor.CollectionStatus) {
		return monitor.CollectionStatus{State: "ready", StorageState: "failed"},
			monitor.CollectionStatus{State: "unavailable", StorageState: "waiting"}
	})
	status := svc.Status(t.Context())
	if len(status) != 4 || status[0].Collection == nil || status[0].Collection.StorageState != "failed" ||
		status[0].Scrapable != status[0].Enabled || status[1].Collection == nil || status[1].Scrapable ||
		status[2].Collection != nil || status[3].Collection != nil {
		t.Fatalf("unexpected sources: %+v", status)
	}
}
