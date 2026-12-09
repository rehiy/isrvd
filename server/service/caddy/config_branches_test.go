package caddy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"isrvd/server/config"
)

func TestIssuerHelperBranches(t *testing.T) {
	if got := buildIssuer(GlobalForm{}); got != nil {
		t.Fatalf("empty issuer = %v", got)
	}
	if got := buildIssuer(GlobalForm{LocalCerts: true}); got["module"] != "internal" {
		t.Fatalf("internal issuer = %v", got)
	}
	if got := buildIssuer(GlobalForm{Email: "a@example.invalid"}); got["module"] != "acme" || got["email"] != "a@example.invalid" || got["ca"] != nil {
		t.Fatalf("email issuer = %v", got)
	}
	if got := buildIssuer(GlobalForm{AcmeCA: "https://ca.invalid"}); got["ca"] != "https://ca.invalid" {
		t.Fatalf("ca issuer = %v", got)
	}
	if got := buildIssuer(GlobalForm{Email: "a", AcmeCA: "b"}); got["email"] != "a" || got["ca"] != "b" {
		t.Fatalf("full issuer = %v", got)
	}

	if index, form := formIssuer(nil); index != -1 || form != (GlobalForm{}) {
		t.Fatalf("empty issuers = %d, %+v", index, form)
	}
	if index, form := formIssuer([]map[string]any{{"module": "other"}}); index != -1 || form != (GlobalForm{}) {
		t.Fatalf("unknown issuer = %d, %+v", index, form)
	}
	if index, form := formIssuer([]map[string]any{{"module": "internal"}}); index != 0 || !form.LocalCerts {
		t.Fatalf("internal = %d, %+v", index, form)
	}
	if index, form := formIssuer([]map[string]any{{"module": "acme", "email": "a", "ca": "b"}}); index != 0 || form.Email != "a" || form.AcmeCA != "b" {
		t.Fatalf("acme = %d, %+v", index, form)
	}
	if index, form := formIssuer([]map[string]any{{"module": "zerossl"}}); index != 0 || form.LocalCerts {
		t.Fatalf("zerossl = %d, %+v", index, form)
	}

	acme := []map[string]any{{"module": "acme", "email": "old"}}
	if got := updateIssuer(acme, GlobalForm{Email: "old"}, nil); len(got) != 1 || got[0]["email"] != "old" {
		t.Fatalf("unchanged issuer = %v", got)
	}
	if got := updateIssuer(nil, GlobalForm{LocalCerts: true}, map[string]any{"module": "internal"}); len(got) != 1 || got[0]["module"] != "internal" {
		t.Fatalf("append issuer = %v", got)
	}
	if got := updateIssuer(nil, GlobalForm{}, nil); len(got) != 0 {
		t.Fatalf("appendless issuer = %v", got)
	}
	if got := updateIssuer([]map[string]any{{"module": "internal"}}, GlobalForm{}, nil); len(got) != 0 {
		t.Fatalf("delete issuer = %v", got)
	}
	if got := updateIssuer([]map[string]any{{"module": "internal"}}, GlobalForm{Email: "new"}, map[string]any{"module": "acme", "email": "new"}); got[0]["module"] != "acme" {
		t.Fatalf("replace issuer = %v", got)
	}
	if got := updateIssuer([]map[string]any{{"module": "acme", "email": "old", "ca": "old-ca"}}, GlobalForm{Email: "new"}, map[string]any{"module": "acme", "email": "new"}); got[0]["email"] != "new" || got[0]["ca"] != nil {
		t.Fatalf("updated acme fields = %v", got)
	}
	if got := updateIssuer([]map[string]any{{"module": "acme"}}, GlobalForm{AcmeCA: "new-ca"}, map[string]any{"module": "acme", "ca": "new-ca"}); got[0]["ca"] != "new-ca" {
		t.Fatalf("updated acme ca = %v", got)
	}
}

func TestGlobalUpdateBranches(t *testing.T) {
	s, _ := newCaddyAdminFake(t)
	ctx := t.Context()
	if err := s.GlobalUpdate(ctx, GlobalForm{}); err != nil {
		t.Fatalf("no-op update = %v", err)
	}
	if err := s.GlobalUpdate(ctx, GlobalForm{LogLevel: "DEBUG", LogFormat: "json", Email: "new@example.invalid", AcmeCA: "https://ca.invalid", OnDemandTLS: true, OnDemandAsk: "https://ask.invalid", GracePeriod: "10s"}); err != nil {
		t.Fatalf("full update = %v", err)
	}
	form, err := s.Global(ctx)
	if err != nil || form.LogLevel != "DEBUG" || form.LogFormat != "json" || form.Email != "new@example.invalid" || form.AcmeCA != "https://ca.invalid" || !form.OnDemandTLS || form.OnDemandAsk != "https://ask.invalid" || form.GracePeriod != "10s" {
		t.Fatalf("global after full update = %+v (%v)", form, err)
	}
	if err := s.GlobalUpdate(ctx, GlobalForm{LogLevel: "INFO"}); err != nil {
		t.Fatalf("reset update = %v", err)
	}
	if form, err = s.Global(ctx); err != nil || form.LogFormat != "" || form.OnDemandTLS || form.Email != "" {
		t.Fatalf("global after reset = %+v (%v)", form, err)
	}
	if err := s.GlobalUpdate(ctx, GlobalForm{LocalCerts: true, OnDemandTLS: true}); err != nil {
		t.Fatalf("local certs update = %v", err)
	}
	if form, err = s.Global(ctx); err != nil || !form.LocalCerts || !form.OnDemandTLS {
		t.Fatalf("global after local certs = %+v (%v)", form, err)
	}

	// A bare config exercises every lazy initialization branch.
	if err := s.ConfigLoad(ctx, json.RawMessage(`{"apps":{}}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.GlobalUpdate(ctx, GlobalForm{LogFormat: "console", Email: "bare@example.invalid", GracePeriod: "3s"}); err != nil {
		t.Fatalf("bare config update = %v", err)
	}
	if form, err = s.Global(ctx); err != nil || form.LogFormat != "console" || form.Email != "bare@example.invalid" {
		t.Fatalf("global after bare config = %+v (%v)", form, err)
	}
	if err := s.ConfigLoad(ctx, json.RawMessage(`{"logging":{"logs":{"default":{}}},"apps":{"tls":{"automation":{"onDemand":{"permission":{"module":"http","endpoint":"old"}},"policies":[{"issuers":[{"module":"internal"}]}]}}}}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.GlobalUpdate(ctx, GlobalForm{LogFormat: "json", OnDemandTLS: true}); err != nil {
		t.Fatalf("existing permission update = %v", err)
	}
	if form, err = s.Global(ctx); err != nil || form.OnDemandAsk != "" || form.LocalCerts {
		t.Fatalf("global after permission update = %+v (%v)", form, err)
	}
	if err := s.ConfigLoad(ctx, json.RawMessage(`{"apps":{"tls":{"automation":{"policies":[{"subjects":["example.invalid"]}]}}}}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.GlobalUpdate(ctx, GlobalForm{OnDemandTLS: true, OnDemandAsk: "https://ask.invalid"}); err != nil {
		t.Fatalf("new policy update = %v", err)
	}
	if form, err = s.Global(ctx); err != nil || form.OnDemandAsk != "https://ask.invalid" {
		t.Fatalf("global after new policy = %+v (%v)", form, err)
	}
}

func TestConfigFailureBranches(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("API-Version", "2.10.0")
		_, _ = w.Write([]byte(`{}`))
	}))
	s, err := NewServiceWithConfig(t.Context(), &config.CaddyConfig{AdminURL: upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	upstream.Close()
	if _, err := s.ConfigAll(t.Context()); err == nil {
		t.Fatal("ConfigAll should fail on a closed admin server")
	}
	if _, err := s.Global(t.Context()); err == nil {
		t.Fatal("Global should fail on a closed admin server")
	}
	if info, err := s.Info(t.Context()); err != nil || info.Available {
		t.Fatalf("Info on closed admin = %+v (%v)", info, err)
	}
	if err := s.ConfigLoad(t.Context(), json.RawMessage(`{"apps":{}}`)); err == nil {
		t.Fatal("ConfigLoad should fail on a closed admin server")
	}
}
