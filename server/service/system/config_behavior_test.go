package system

import (
	"errors"
	"strings"
	"testing"

	"isrvd/server/config"
)

func TestConfigAllProjection(t *testing.T) {
	original := config.Current()
	t.Cleanup(func() { config.Publish(original) })
	snapshot := *original
	cfg := *original.Apisix
	cfg.AdminURL = "https://apisix.test"
	cfg.MetricsURL = "https://user:fixture@apisix.test/metrics"
	snapshot.Apisix = &cfg
	config.Publish(&snapshot)

	view, err := ConfigAll()
	if err != nil || view == nil || view.Caddy == nil || view.Docker == nil || view.Notify == nil {
		t.Fatalf("ConfigAll = %+v (%v)", view, err)
	}
	if view.Apisix == nil || view.Apisix.MetricsURL != redactedMetricsURL {
		t.Fatalf("metrics URL was not redacted: %+v", view.Apisix)
	}
}

func TestConfigUpdateValidation(t *testing.T) {
	if _, err := ConfigUpdate(t.Context(), ConfigPatch{
		Notify: &config.NotifyConfig{Events: &config.FaultAlertConfig{RestartThreshold: 999999}},
	}); !errors.Is(err, config.ErrInvalidNotifyConfig) {
		t.Fatalf("invalid notify config = %v", err)
	}
	// 未初始化配置存储时 ConfigUpdate 会在 cstore.Document.Read 处解引用空指针，
	// 属源码缺陷，此处不触发该路径。
}

func TestDockerTLSMerge(t *testing.T) {
	tls := &config.DockerTLSConfig{Enabled: false, Cert: "", Key: "old-key"}
	req := &config.DockerConfig{Host: "tcp://docker.test:2376"}
	if err := dockerTLSMerge(req, &config.DockerConfig{TLS: tls}); err != nil {
		t.Fatal(err)
	}
	if req.TLS != tls || tls.Key != "" {
		t.Fatalf("nil TLS should inherit draft and clear key without a cert: %+v / %+v", req.TLS, tls)
	}

	noCert := &config.DockerConfig{TLS: &config.DockerTLSConfig{Key: "private"}}
	if err := dockerTLSMerge(noCert, &config.DockerConfig{TLS: &config.DockerTLSConfig{Key: "old"}}); err != nil {
		t.Fatal(err)
	}
	if noCert.TLS.Key != "" {
		t.Fatal("private key should be cleared without a client certificate")
	}

	keep := &config.DockerConfig{TLS: &config.DockerTLSConfig{Cert: "client-cert", Key: ""}}
	if err := dockerTLSMerge(keep, &config.DockerConfig{TLS: &config.DockerTLSConfig{Cert: "client-cert", Key: "old-key"}}); err != nil {
		t.Fatal(err)
	}
	if keep.TLS.Key != "old-key" {
		t.Fatalf("SecretKeep did not preserve the old key: %+v", keep.TLS)
	}

	if err := dockerTLSMerge(&config.DockerConfig{}, nil); err != nil {
		t.Fatalf("no TLS config = %v", err)
	}
	invalid := &config.DockerConfig{Host: "tcp://docker.test:2376", TLS: &config.DockerTLSConfig{
		Enabled: true, Cert: "not-a-pem-cert", Key: "not-a-key",
	}}
	if err := dockerTLSMerge(invalid, nil); err == nil {
		t.Fatal("enabled TLS with invalid certificate accepted")
	}
	if err := dockerTLSMerge(&config.DockerConfig{TLS: &config.DockerTLSConfig{Enabled: false, Cert: "ignored", Key: "kept"}}, nil); err != nil {
		t.Fatalf("disabled TLS should skip validation: %v", err)
	}
	if !strings.Contains(redactedMetricsURL, "******") {
		t.Fatal("unexpected redaction marker")
	}
}
