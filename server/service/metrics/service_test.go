package metrics

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"isrvd/server/service/apisix"
	"isrvd/server/service/caddy"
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

func TestGatewaySourcesScrapeWithoutAdminService(t *testing.T) {
	body := []byte("# TYPE raw_counter counter\nraw_counter{instance=\"raw\"} 3\n")
	var requests atomic.Int64
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected source request: %s, %v", r.URL.Path, r.Header)
		}
		requests.Add(1)
		_, _ = w.Write(body)
	}))
	t.Cleanup(endpoint.Close)
	for _, check := range []struct {
		name string
		read func(context.Context, string) ([]byte, error)
	}{
		{GatewayApisix, apisix.ScrapeMetrics},
		{GatewayCaddy, caddy.ScrapeMetrics},
	} {
		t.Run(check.name, func(t *testing.T) {
			svc := NewService(false, nil)
			svc.AddGateway(check.name, endpoint.URL+"/metrics", check.read, nil)
			raw, err := svc.Scrape(t.Context(), check.name)
			if err != nil || !bytes.Equal(raw, body) {
				t.Fatalf("raw metrics changed: %q, %v", raw, err)
			}
			status := svc.Status(t.Context())
			for _, source := range status {
				if source.Name == check.name && (!source.Configured || !source.Scrapable || source.Available || source.Enabled || source.Collection != nil) {
					t.Fatalf("scrape must not depend on Admin API: %+v", source)
				}
			}
			before := requests.Load()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := svc.Scrape(ctx, check.name); !errors.Is(err, context.Canceled) || requests.Load() != before {
				t.Fatalf("canceled scrape requested source: %v", err)
			}
		})
	}
}
