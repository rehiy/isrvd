package system

import (
	"encoding/json"
	"testing"

	"isrvd/server/config"
)

func TestConfigViewJSON(t *testing.T) {
	snapshot := &config.Snapshot{
		Server: &config.ServerConfig{Title: "example", ListenAddr: ":8080", RootDirectory: "/config", MaxUploadSize: 1024,
			AllowedOrigins: []string{"https://example.test"}, JWTExpiration: 3600, OpenAPI: true, Debug: true,
			JWTSecret: "jwt-fixture", DataSecret: "data-fixture"},
		Password: &config.PasswordConfig{MinLength: 8},
		Passkey:  &config.PasskeyConfig{Enabled: true, RPOrigins: []string{}},
		OIDC: &config.OIDCConfig{Enabled: true, IssuerURL: "https://issuer.test", ClientID: "id", ClientSecret: "oidc-fixture",
			RedirectURL: "https://example.test/callback", UsernameClaim: "sub", Scopes: []string{"openid"}, LoginLabel: "Sign in"},
		THA:     &config.THAConfig{HeaderName: "X-User", TrustedCIDRs: []string{"127.0.0.1/32"}},
		Copilot: &config.CopilotConfig{Model: "demo", BaseURL: "https://copilot.test", APIKey: "copilot-fixture"},
		Notify: &config.NotifyConfig{
			Webhooks: []*config.WebhookConfig{nil, {Name: "hook", URL: "https://webhook.test/path?token=editable", Template: "{}"}},
			Rules:    []*config.AlertRule{nil, {Metric: "cpu", Threshold: 90, Duration: 3}},
			Events:   &config.FaultAlertConfig{CronEnabled: true, RestartThreshold: 3, RestartWindow: 300, CertificateDays: 14},
		},
		Apisix: &config.ApisixConfig{AdminURL: "https://apisix.test", AdminKey: "apisix-fixture", MetricsURL: "https://user:fixture@apisix.test/metrics"},
		Caddy:  &config.CaddyConfig{},
		Docker: &config.DockerConfig{
			Host: "tcp://docker.test:2376", ContainerRoot: "/config/containers",
			TLS:        &config.DockerTLSConfig{Enabled: true, CA: "ca", Cert: "client-cert", Key: "key-fixture"},
			Registries: []*config.DockerRegistry{nil, {Name: "example", Description: "demo", URL: "registry.test", Username: "user", Password: "password-fixture"}},
		},
		Monitor:     &config.MonitorConfig{Interval: 30},
		Metrics:     &config.MetricsConfig{HostEnabled: true},
		Marketplace: &config.MarketplaceConfig{},
		Links:       []*config.LinkConfig{nil, {Label: "Example", URL: "https://example.test"}},
		Members:     map[string]*config.MemberConfig{"alice": {Password: "member-fixture"}},
	}
	view, err := projectConfig(snapshot, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"server":{"title":"example","listenAddr":":8080","rootDirectory":"/config","maxUploadSize":1024,"allowedOrigins":["https://example.test"],"jwtExpiration":3600,"openapi":true,"debug":true},` +
		`"password":{"disabled":false,"minLength":8},"passkey":{"enabled":true,"rpName":"","rpId":"","rpOrigins":[],"timeout":0},` +
		`"oidc":{"enabled":true,"issuerUrl":"https://issuer.test","clientId":"id","redirectUrl":"https://example.test/callback","usernameClaim":"sub","scopes":["openid"],"loginLabel":"Sign in"},` +
		`"tha":{"enabled":false,"headerName":"X-User","trustedCIDRs":["127.0.0.1/32"]},"copilot":{"model":"demo","baseUrl":"https://copilot.test"},` +
		`"notify":{"webhooks":[null,{"name":"hook","url":"https://webhook.test/path?token=editable","template":"{}"}],"rules":[null,{"metric":"cpu","threshold":90,"duration":3}],"events":{"containerEnabled":false,"cronEnabled":true,"certificateEnabled":false,"nodeEnabled":false,"restartThreshold":3,"restartWindow":300,"certificateDays":14}},` +
		`"apisix":{"adminUrl":"https://apisix.test","metricsUrl":"******"},"caddy":{"adminUrl":""},` +
		`"docker":{"host":"tcp://docker.test:2376","tls":{"enabled":true,"skipVerify":false,"ca":"ca","cert":"client-cert"},"containerRoot":"/config/containers","registries":[null,{"name":"example","description":"demo","url":"registry.test","username":"user"}]},` +
		`"monitor":{"interval":30},"metrics":{"hostEnabled":true,"containersEnabled":false},"marketplace":{"url":""},"portmap":null,"links":[null,{"label":"Example","url":"https://example.test","icon":""}]}`
	if string(got) != want {
		t.Fatalf("configuration JSON changed: got\n%s\nwant\n%s", got, want)
	}

	view.Server.AllowedOrigins[0] = "new-origin"
	view.OIDC.Scopes[0] = "new-scope"
	view.THA.TrustedCIDRs[0] = "new-cidr"
	view.Notify.Webhooks[1].URL = "new-webhook"
	view.Notify.Rules[1].Threshold = 5
	view.Notify.Events.CronEnabled = false
	view.Docker.Registries[1].Name = "new-registry"
	view.Links[1].Label = "new-link"
	if snapshot.Server.AllowedOrigins[0] != "https://example.test" || snapshot.OIDC.Scopes[0] != "openid" ||
		snapshot.THA.TrustedCIDRs[0] != "127.0.0.1/32" || snapshot.Notify.Webhooks[1].URL != "https://webhook.test/path?token=editable" ||
		snapshot.Notify.Rules[1].Threshold != 90 || !snapshot.Notify.Events.CronEnabled ||
		snapshot.Docker.Registries[1].Name != "example" || snapshot.Links[1].Label != "Example" {
		t.Fatal("editing the response mutated the config snapshot")
	}

	agent, err := projectConfig(snapshot, true)
	if err != nil {
		t.Fatal(err)
	}
	if agent.Password != nil || agent.Passkey != nil || agent.OIDC != nil || agent.THA != nil || agent.Server == nil {
		t.Fatal("unexpected authentication configuration in agent response")
	}
}

func TestMetricsURLRedaction(t *testing.T) {
	for input, want := range map[string]string{
		"":                                       "",
		"https://apisix.test/metrics":            "https://apisix.test/metrics",
		"https://user:fixture@apisix.test/path":  redactedMetricsURL,
		"https://apisix.test/path?token=fixture": redactedMetricsURL,
		"https://apisix.test/path#fixture":       redactedMetricsURL,
		"https://apisix.test/%":                  redactedMetricsURL,
	} {
		if got := metricsURLRedact(input); got != want {
			t.Errorf("metrics URL redaction: got %q, want %q", got, want)
		}
	}
}
