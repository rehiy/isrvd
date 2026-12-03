package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/overview"
)

func TestGatewayBootstrapSkipsLocalBusinessProbes(t *testing.T) {
	previous := config.Current()
	snapshot := *previous
	snapshot.THA = &config.THAConfig{
		Enabled: true, HeaderName: "X-Test-User", TrustedCIDRs: []string{"127.0.0.1"},
	}
	snapshot.Copilot = &config.CopilotConfig{BaseURL: "https://example.test", APIKey: "fixture"}
	snapshot.Members = map[string]*config.MemberConfig{"owner": {Username: "owner", Founder: true}}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	accountService := account.NewService()
	t.Cleanup(accountService.Close)
	app := &App{
		lifecycleCtx: t.Context(),
		serviceGeneration: &serviceGeneration{
			accountSvc: accountService, overviewSvc: overview.NewService(),
		},
	}
	var calls int
	app.availability.Store(&availableServices{probes: map[string]func(context.Context) bool{
		"node": nil,
		"apisix": func(context.Context) bool {
			calls++
			return true
		},
	}})
	app.resetRequestContext()
	t.Cleanup(app.requestsCancel)
	originalApp := running.Swap(app)
	t.Cleanup(func() { running.Store(originalApp) })

	for _, username := range []string{"", "owner"} {
		req := httptest.NewRequest(http.MethodGet, "/api/overview/bootstrap", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Test-User", username)
		account.TrustGatewayIdentity(req)

		status, body, err := GatewayBootstrap(req)
		if err != nil || status != http.StatusOK {
			t.Fatalf("bootstrap returned %d, error %v", status, err)
		}
		var response struct {
			Success bool              `json:"success"`
			Payload BootstrapResponse `json:"payload"`
		}
		if err := json.Unmarshal(body, &response); err != nil {
			t.Fatal(err)
		}
		data := response.Payload
		if !response.Success || data.Auth == nil || data.Auth.Username != username {
			t.Fatalf("unexpected bootstrap identity: %+v", data.Auth)
		}
		if username == "" {
			if data.Config != nil || data.Probe != nil {
				t.Fatal("anonymous bootstrap exposed authenticated data")
			}
		} else if data.Config == nil || data.Probe == nil || !data.Probe.Node || !data.Probe.Copilot || data.Probe.Apisix {
			t.Fatalf("unexpected node-view bootstrap: %+v", data)
		}
	}
	if calls != 0 {
		t.Fatalf("node-view bootstrap ran %d center business probes", calls)
	}
	local := &BootstrapResponse{}
	app.fillBootstrap(t.Context(), "owner", true, local)
	if calls != 1 || !local.Probe.Apisix {
		t.Fatal("local bootstrap did not run its business probe")
	}
}
