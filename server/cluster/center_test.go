package cluster

import (
	"strings"
	"testing"

	"isrvd/server/app"
	"isrvd/server/cluster/gateway"
	"isrvd/server/config"
)

func TestLoopbackListen(t *testing.T) {
	listener, err := loopbackListen()
	if err != nil {
		t.Fatalf("loopbackListen: %v", err)
	}
	defer listener.Close()
	addr := listener.Addr().String()
	if !strings.HasPrefix(addr, "127.0.0.1:") || addr == "127.0.0.1:0" {
		t.Fatalf("listener address = %q, want loopback with assigned port", addr)
	}
}

func TestNodePermissionRoutes(t *testing.T) {
	want := []struct {
		key, method, path, label string
	}{
		{"GET /api/node/nodes", "GET", "/node/nodes", "查询节点列表"},
		{"POST /api/node", "POST", "/node", "创建节点"},
		{"PUT /api/node/:id", "PUT", "/node/:id", "更新节点"},
		{"POST /api/node/:id/revoke", "POST", "/node/:id/revoke", "吊销节点"},
		{"DELETE /api/node/:id", "DELETE", "/node/:id", "删除节点"},
		{"PUT /api/node/:id/portmap", "PUT", "/node/:id/portmap", "配置节点端口转发"},
	}
	routes := nodePermissionRoutes()
	if len(routes) != len(want) || len(routes) != len(gateway.PermissionRoutes()) {
		t.Fatalf("routes = %d, want %d", len(routes), len(want))
	}
	seen := map[string]bool{}
	for i, route := range routes {
		entry := want[i]
		if route.Key != entry.key || route.Method != entry.method || route.Path != entry.path ||
			route.Label != entry.label || route.Module != "node" {
			t.Fatalf("route %d = %+v, want %+v", i, route, entry)
		}
		if route.Path != strings.TrimPrefix(entry.key[len(entry.method)+1:], app.APINamespace) {
			t.Fatalf("route %d path = %q", i, route.Path)
		}
		if seen[route.Key] {
			t.Fatalf("duplicate route key %q", route.Key)
		}
		seen[route.Key] = true
	}
}

func publishNotify(t *testing.T, notify *config.NotifyConfig) {
	t.Helper()
	original := config.Current()
	t.Cleanup(func() { config.Publish(original) })
	snapshot := *original
	snapshot.Notify = notify
	config.Publish(&snapshot)
}

func TestNodeAlertsWithoutNotifyConfig(t *testing.T) {
	publishNotify(t, nil)
	if nodeAlertsEnabled() {
		t.Fatal("nodeAlertsEnabled() = true without notify config")
	}
	nodeStatusNotify("node-1", "example", false, 0)
	nodeStatusNotify("node-1", "example", true, 0)
	if nodeAlertsEnabled() {
		t.Fatal("nodeStatusNotify changed alert availability")
	}
}

func TestNodeAlertsWithEventsButNoWebhook(t *testing.T) {
	publishNotify(t, &config.NotifyConfig{Events: &config.FaultAlertConfig{NodeEnabled: true}})
	if nodeAlertsEnabled() {
		t.Fatal("nodeAlertsEnabled() = true without webhook channels")
	}
	nodeStatusNotify("node-1", "example", false, 0)
	nodeStatusNotify("node-1", "example", true, 0)
	if !config.Current().Notify.Events.NodeEnabled || nodeAlertsEnabled() {
		t.Fatal("node notify left an unexpected state")
	}
}
