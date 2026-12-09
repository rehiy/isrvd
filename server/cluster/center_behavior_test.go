package cluster

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
)

func TestNodeAlertsWithWebhooks(t *testing.T) {
	received := make(chan string, 4)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	publishNotify(t, &config.NotifyConfig{
		Events:   &config.FaultAlertConfig{NodeEnabled: true},
		Webhooks: []*config.WebhookConfig{{URL: hook.URL}},
	})
	if !nodeAlertsEnabled() {
		t.Fatal("node alerts should be enabled")
	}
	nodeStatusNotify("node-1", "edge", false, 90*time.Second)
	select {
	case body := <-received:
		if !strings.Contains(body, "node.alert") || !strings.Contains(body, "已离线") || !strings.Contains(body, "90") {
			t.Fatalf("offline event = %q", body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("offline event was not delivered")
	}
	nodeStatusNotify("node-1", "edge", true, 90*time.Second)
	select {
	case body := <-received:
		if !strings.Contains(body, "node.recover") || !strings.Contains(body, "已恢复上线") || !strings.Contains(body, "info") {
			t.Fatalf("recover event = %q", body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("recover event was not delivered")
	}
	publishNotify(t, &config.NotifyConfig{Events: &config.FaultAlertConfig{}})
	if nodeAlertsEnabled() {
		t.Fatal("disabled node alerts reported enabled")
	}
	nodeStatusNotify("node-1", "edge", false, time.Second)
}

func TestRunCenterLifecycle(t *testing.T) {
	dir := t.TempDir()
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	_ = probe.Close()
	configPath := filepath.Join(dir, "config.yml")
	content := fmt.Sprintf(`schema:
  version: 2
server:
  listenAddr: %q
  rootDirectory: %q
  jwtSecret: "0123456789abcdef0123456789abcdef"
  dataSecret: "fedcba9876543210fedcba9876543210"
`, addr, dir)
	if err := os.WriteFile(configPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	previous := config.Current()
	t.Setenv("ISRVD_CONFIG", configPath)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = config.Close()
		config.Publish(previous)
		select {
		case <-config.ReloadCh:
		default:
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunCenter(ctx) }()
	client := &http.Client{Timeout: 3 * time.Second}
	var status int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get("http://" + addr + "/api/node/nodes")
		if err == nil {
			status = resp.StatusCode
			_ = resp.Body.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status == 0 || status >= http.StatusInternalServerError {
		t.Fatalf("center gateway status = %d", status)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunCenter: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("RunCenter did not shut down")
	}
}
