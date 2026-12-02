package notify

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/apisix"
	"isrvd/server/config"
)

type faultPollCounts struct {
	docker, caddy, apisix int
}

func (p *faultPollCounts) ContainerList(context.Context, bool, ...string) ([]container.Summary, error) {
	p.docker++
	return nil, nil
}

func (p *faultPollCounts) ContainerInspect(context.Context, string) (container.InspectResponse, error) {
	return container.InspectResponse{}, nil
}

func (p *faultPollCounts) CertList(context.Context) ([]CaddyCert, bool, error) {
	p.caddy++
	return nil, true, nil
}

func (p *faultPollCounts) SSLList(context.Context) ([]apisix.SSL, error) {
	p.apisix++
	return nil, nil
}

func TestFaultWatcherWakeOnlyPollsNewSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var counts faultPollCounts
		var apisixSource ApisixFaultSource
		watcher := NewFaultWatcher(&config.NotifyConfig{
			Events:   &config.FaultAlertConfig{ContainerEnabled: true, CertificateEnabled: true},
			Webhooks: []*config.WebhookConfig{{URL: "https://example.test"}},
		}, FaultSources{
			Docker: &counts,
			Gateways: func() (CaddyFaultSource, ApisixFaultSource) {
				return &counts, apisixSource
			},
		}, nil)
		watcher.Start(t.Context())
		defer watcher.Stop()
		synctest.Wait()
		if counts.docker != 1 || counts.caddy != 1 || counts.apisix != 0 {
			t.Fatalf("initial counts = %+v", counts)
		}
		apisixSource = &counts
		watcher.Wake()
		synctest.Wait()
		if counts.docker != 1 || counts.caddy != 1 || counts.apisix != 1 {
			t.Fatalf("counts after recovery = %+v", counts)
		}
	})
}
