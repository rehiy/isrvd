package node

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"isrvd/server/config"
)

func initNodeTestConfig(t *testing.T) {
	t.Helper()
	original := config.Current()
	t.Cleanup(func() { config.Publish(original) })
	t.Setenv("ISRVD_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })
}

func TestNodeConfigAppliesOnlyExplicitly(t *testing.T) {
	initNodeTestConfig(t)
	rootA, rootB := t.TempDir(), t.TempDir()
	cfgA := &config.Snapshot{Server: &config.ServerConfig{RootDirectory: rootA}}
	cfgB := &config.Snapshot{Server: &config.ServerConfig{RootDirectory: rootB}}
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	oldRule := PortMap{Proto: ProtoTCP, Bind: "127.0.0.1", Listen: probe.Addr().(*net.TCPAddr).Port, Target: "127.0.0.1:80"}
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	key := oldRule.key()
	legacyRule := oldRule
	legacyRule.Bind = ""
	seed := func(root string, records []*Node) {
		t.Helper()
		ts, err := config.OpenDataAt[[]*Node](nodeListFile, root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ts.Get(); err != nil {
			t.Fatal(err)
		}
		if err := ts.Set(records); err != nil {
			t.Fatal(err)
		}
	}
	seed(rootA, []*Node{
		{ID: "keep", Name: "old keep", Status: StatusActive, TokenHash: "same-token"},
		{ID: "change", Name: "old change", Status: StatusActive, TokenHash: "old-token", PortMaps: []PortMap{legacyRule}},
		{ID: "pending", Status: StatusActive, TokenHash: "pending-token"},
	})
	svc, err := NewService(cfgA)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	if rules := svc.nodes.byID("change").PortMaps; len(rules) != 1 || rules[0] != oldRule {
		t.Fatalf("saved rule without bind should use loopback: %+v", rules)
	}
	kept := &nodeConn{nodeID: "keep", tokenHash: "same-token"}
	changed := &nodeConn{nodeID: "change", tokenHash: "old-token"}
	pending := svc.nodes.byID("pending")
	svc.conns["keep"], svc.conns["change"], svc.connecting["pending"] = kept, changed, pending
	listener := svc.listeners[key]
	if listener == nil || listener.nodeID != "change" {
		t.Fatal("saved port map did not restore a loopback listener")
	}

	pathB := filepath.Join(rootB, nodeListFile)
	if err := os.WriteFile(pathB, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	config.Publish(cfgB)
	if list := svc.NodeList(); len(list) != 3 || svc.nodes.root != rootA {
		t.Fatalf("read unexpectedly changed state: %+v", list)
	}
	if err := svc.ApplyConfig(cfgB); err == nil {
		t.Fatal("malformed node file should reject reconfiguration")
	}
	if svc.nodes.root != rootA || svc.conns["change"] != changed || svc.connecting["pending"] != pending || svc.listeners[key] != listener || listener.closed {
		t.Fatal("failed application detached existing service state")
	}
	if err := os.Remove(pathB); err != nil {
		t.Fatal(err)
	}
	seed(rootB, []*Node{
		{ID: "keep", Name: "new keep", Status: StatusActive, TokenHash: "same-token"},
		{ID: "change", Name: "new change", Status: StatusActive, TokenHash: "new-token"},
		{ID: "pending", Status: StatusActive, TokenHash: "changed-pending-token"},
	})
	if err := svc.ApplyConfig(cfgB); err != nil {
		t.Fatal(err)
	}
	if svc.nodes.root != rootB || svc.conns["keep"] != kept || svc.connecting["pending"] != nil || svc.listeners[key] != nil || !listener.closed {
		t.Fatal("successful application did not reconcile node service state")
	}
	if _, err := svc.connFor("change"); !errors.Is(err, errOffline) {
		t.Fatalf("changed credentials did not invalidate the existing connection: %v", err)
	}
	if _, err := svc.portmapOpen(listener, &oldRule.Target); !errors.Is(err, errOffline) {
		t.Fatalf("retired listener accepted a request: %v", err)
	}
	if err := svc.ApplyConfig(cfgA); err != nil {
		t.Fatal(err)
	}
	if svc.attach(&nodeConn{nodeID: "pending"}, pending) {
		t.Fatal("invalidated handshake attached after the old root was restored")
	}
}

func TestNodePortMapRebindRollsBackListener(t *testing.T) {
	initNodeTestConfig(t)
	svc, err := NewService(&config.Snapshot{Server: &config.ServerConfig{RootDirectory: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	node, err := svc.NodeCreate(&NodeRequest{Name: "rebind"})
	if err != nil {
		t.Fatal(err)
	}

	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = occupied.Close() })
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	original := PortMap{Proto: ProtoTCP, Bind: "127.0.0.1", Listen: probe.Addr().(*net.TCPAddr).Port, Target: "127.0.0.1:80"}
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	id := node.Node.ID
	update := func(rules ...PortMap) error {
		_, err := svc.NodePortMapUpdate(id, &PortMapRequest{PortMaps: rules})
		return err
	}
	withoutBind := original
	withoutBind.Bind = ""
	if err := update(withoutBind); err != nil {
		t.Fatal(err)
	}
	listener := svc.listeners[original.key()]
	if listener == nil || listener.closer.(net.Listener).Addr().String() != original.key().address() {
		t.Fatal("a rule without bind must listen on IPv4 loopback")
	}

	wildcard, blocked := original, original
	wildcard.Bind = "0.0.0.0"
	blocked.Listen = occupied.Addr().(*net.TCPAddr).Port
	if err := update(wildcard, blocked); err == nil {
		t.Fatal("expected the occupied listener to fail")
	}
	rules := svc.nodes.byID(id).PortMaps
	if len(rules) != 1 || rules[0] != original || svc.listeners[original.key()] == nil || svc.listeners[wildcard.key()] != nil {
		t.Fatalf("failed rebind did not restore the previous state: %+v", rules)
	}

	if err := update(wildcard); err != nil {
		t.Fatal(err)
	}
	if svc.listeners[wildcard.key()] == nil || svc.listeners[original.key()] != nil {
		t.Fatal("successful update did not replace the original listener")
	}
}
