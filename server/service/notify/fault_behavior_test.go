package notify

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"

	"isrvd/pkgs/apisix"
	"isrvd/server/config"
)

type dockerFaultFake struct {
	list       []container.Summary
	listErr    error
	inspects   map[string]container.InspectResponse
	inspectErr error
	calls      int
}

func (f *dockerFaultFake) ContainerList(context.Context, bool, ...string) ([]container.Summary, error) {
	return f.list, f.listErr
}

func (f *dockerFaultFake) ContainerInspect(_ context.Context, id string) (container.InspectResponse, error) {
	f.calls++
	if f.inspectErr != nil {
		return container.InspectResponse{}, f.inspectErr
	}
	return f.inspects[id], nil
}

type caddyFaultFake struct {
	certs    []CaddyCert
	complete bool
	err      error
}

func (f caddyFaultFake) CertList(context.Context) ([]CaddyCert, bool, error) {
	return f.certs, f.complete, f.err
}

type apisixFaultFake struct {
	list []apisix.SSL
	err  error
}

func (f apisixFaultFake) SSLList(context.Context) ([]apisix.SSL, error) {
	return f.list, f.err
}

func newFaultWatcher(sources FaultSources) *FaultWatcher {
	w := NewFaultWatcher(&config.NotifyConfig{Events: &config.FaultAlertConfig{
		ContainerEnabled: true, CronEnabled: true, CertificateEnabled: true,
	}}, sources, nil)
	return w
}

func TestCheckContainerFaultTransitions(t *testing.T) {
	w := newFaultWatcher(FaultSources{})
	now := time.Now()
	base := container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{
		State: &container.State{Running: true, Health: &container.Health{Status: "healthy"}},
	}}
	for _, tt := range []struct {
		name       string
		state      *container.State
		restarts   int
		wantFiring bool
	}{
		{"healthy", base.State, 0, false},
		{"restarting", &container.State{Restarting: true}, 0, true},
		{"dead", &container.State{Status: "dead"}, 0, true},
		{"oom", &container.State{OOMKilled: true}, 0, true},
		{"exit", &container.State{Status: "exited", ExitCode: 1}, 0, true},
		{"unhealthy", &container.State{Running: true, Health: &container.Health{Status: "unhealthy"}}, 0, true},
		{"restarts", &container.State{Running: true, Health: &container.Health{Status: "healthy"}}, 3, true},
		{"recovered", base.State, 3, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			info := container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{State: tt.state, RestartCount: tt.restarts}}
			at := now
			if tt.name == "recovered" {
				at = now.Add(time.Hour)
			}
			w.checkContainer("c1", "demo", info, at)
			if got := w.containers["c1"].firing; got != tt.wantFiring {
				t.Fatalf("firing = %v, want %v", got, tt.wantFiring)
			}
		})
	}
	// 计数器回退与重启窗口裁剪
	w.checkContainer("c2", "other", container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{RestartCount: 10, State: &container.State{}}}, now)
	w.checkContainer("c2", "other", container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{RestartCount: 2, State: &container.State{}}}, now)
	if w.containers["c2"].lastRestarts != 2 {
		t.Fatal("restart counter was not reset")
	}
	w.checkContainer("c2", "other", container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{RestartCount: 3, State: &container.State{}}}, now.Add(time.Hour))
	if len(w.containers["c2"].restarts) != 1 {
		t.Fatal("old restart samples were not pruned")
	}
	// 非运行且无故障时不触发通知
	w.checkContainer("c3", "idle", container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{State: &container.State{Status: "created"}}}, now)
	if w.containers["c3"].firing {
		t.Fatal("idle container fired an alert")
	}
}

func TestPollContainersBranches(t *testing.T) {
	healthy := container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{State: &container.State{Running: true}}}
	docker := &dockerFaultFake{
		list: []container.Summary{
			{ID: "c1", Labels: map[string]string{"isrvd.notify.ignore": "true"}},
			{ID: "c2"},
			{ID: "c3"},
		},
		inspects: map[string]container.InspectResponse{"c2": healthy},
	}
	w := newFaultWatcher(FaultSources{Docker: docker})
	w.containers["gone"] = &containerFaultState{}
	w.pollContainers(context.Background(), time.Now())
	if _, ok := w.containers["gone"]; ok {
		t.Fatal("removed container state was not cleared")
	}
	if _, ok := w.containers["c2"]; !ok {
		t.Fatal("valid container was not checked")
	}
	if _, ok := w.containers["c1"]; ok {
		t.Fatal("ignored container was checked")
	}
	if docker.calls != 2 {
		t.Fatalf("inspect calls = %d", docker.calls)
	}
	docker.listErr = errors.New("daemon unavailable")
	w.pollContainers(context.Background(), time.Now())
	docker.listErr = nil
	docker.inspectErr = errors.New("inspect failed")
	w.pollContainers(context.Background(), time.Now())
	docker.inspectErr = nil
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	w.pollContainers(cancelled, time.Now())
}

func testCertificatePEM(t *testing.T, notAfter time.Time) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "example.invalid"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestCheckCertificatesAndPollSources(t *testing.T) {
	w := newFaultWatcher(FaultSources{})
	now := time.Now()
	soon := now.Add(3 * 24 * time.Hour)
	later := now.Add(90 * 24 * time.Hour)
	w.checkCertificates("caddy", []certificateExpiry{
		{key: "pem:one", id: "pem:one", subject: "one", notAfter: later},
		{key: "pem:one", id: "pem:one", subject: "one", notAfter: soon},
		{key: "pem:two", id: "pem:two", subject: "two", notAfter: now.Add(-time.Hour)},
		{key: "", id: "unknown"},
		{id: "fallback", subject: "fallback"},
	}, now, true)
	if len(w.certificates) != 2 {
		t.Fatalf("certificate states = %d", len(w.certificates))
	}
	if w.certificates["caddy:pem:two"].level != "critical" {
		t.Fatal("expired certificate was not critical")
	}
	// 相同到期时间在提醒间隔内不重复发送
	w.checkCertificates("caddy", []certificateExpiry{{key: "pem:one", subject: "one", notAfter: soon}}, now, true)
	// 有效期恢复后清除状态
	w.checkCertificates("caddy", []certificateExpiry{{key: "pem:one", subject: "one", notAfter: later}}, now, true)
	if _, ok := w.certificates["caddy:pem:one"]; ok {
		t.Fatal("recovered certificate state was not removed")
	}
	// 不完整列表不清理旧状态；无法解析的 PEM 保护 caddy:pem: 身份
	w.checkCertificates("caddy", []certificateExpiry{{key: "", id: "x"}}, now, false)
	w.checkCertificates("caddy", nil, now, true)
	w.pollCaddyCertificates(context.Background(), now, caddyFaultFake{certs: []CaddyCert{
		{Key: "pem:one", AlertKey: "pem:one", Subject: "one", NotAfter: &soon},
		{Key: "pem:no-expiry", AlertKey: "", Subject: "unknown"},
	}, complete: true})
	w.pollCaddyCertificates(context.Background(), now, caddyFaultFake{err: errors.New("caddy failed")})
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	w.pollCaddyCertificates(cancelled, now, caddyFaultFake{})
	validPEM := testCertificatePEM(t, soon)
	disabled := 0
	w.pollApisixCertificates(context.Background(), now, apisixFaultFake{list: []apisix.SSL{
		{ID: "disabled", Status: &disabled, Cert: validPEM},
		{ID: "valid", Snis: []string{"example.invalid"}, Cert: validPEM},
		{ID: "invalid", Cert: "not-a-cert"},
	}})
	if _, ok := w.certificates["apisix:valid"]; !ok {
		t.Fatal("APISIX certificate state was not created")
	}
	w.pollApisixCertificates(context.Background(), now, apisixFaultFake{err: errors.New("apisix failed")})
	w.pollApisixCertificates(cancelled, now, apisixFaultFake{})
}

func TestFaultWatcherConstructorsAndWake(t *testing.T) {
	var nilWatcher *FaultWatcher
	nilWatcher.Wake()
	cfg := &config.NotifyConfig{
		Events:   &config.FaultAlertConfig{ContainerEnabled: true, CertificateEnabled: true},
		Webhooks: []*config.WebhookConfig{{URL: "https://hooks.example.invalid"}},
	}
	first := NewFaultWatcher(cfg, FaultSources{DockerKey: "docker-1", CaddyKey: "caddy-1", ApisixKey: "apisix-1"}, nil)
	first.containers["c1"] = &containerFaultState{}
	first.certificates["caddy:cert"] = &certificateFaultState{}
	first.certificates["apisix:cert"] = &certificateFaultState{}
	inherited := NewFaultWatcher(cfg, FaultSources{DockerKey: "docker-1", CaddyKey: "caddy-1", ApisixKey: "apisix-1"}, first)
	if len(inherited.containers) != 1 || len(inherited.certificates) != 2 {
		t.Fatal("same-source state was not inherited")
	}
	changed := NewFaultWatcher(cfg, FaultSources{DockerKey: "docker-2", CaddyKey: "caddy-2", ApisixKey: "apisix-2"}, first)
	if len(changed.containers) != 0 || len(changed.certificates) != 0 {
		t.Fatal("changed-source state was not cleared")
	}
	disabled := NewFaultWatcher(&config.NotifyConfig{}, FaultSources{}, inherited)
	if len(disabled.containers) != 0 {
		t.Fatal("disabled watcher kept container state")
	}
	wake := make(chan struct{}, 1)
	first.wake = wake
	first.Wake()
	first.Wake()
	if len(wake) != 1 {
		t.Fatal("wake channel is not bounded")
	}
}
