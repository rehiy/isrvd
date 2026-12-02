package node

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"isrvd/server/config"
)

func TestNodeConfigAppliesOnlyExplicitly(t *testing.T) {
	original := config.Current()
	t.Cleanup(func() { config.Publish(original) })
	t.Setenv("ISRVD_CONFIG", filepath.Join(t.TempDir(), "config.yml"))
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })
	rootA, rootB := t.TempDir(), t.TempDir()
	cfgA := &config.Snapshot{Server: &config.ServerConfig{RootDirectory: rootA}}
	cfgB := &config.Snapshot{Server: &config.ServerConfig{RootDirectory: rootB}}
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	oldRule := PortMap{Proto: ProtoTCP, Listen: probe.Addr().(*net.TCPAddr).Port, Target: "127.0.0.1:80"}
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	key := portKey{oldRule.Proto, oldRule.Listen}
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
		{ID: "change", Name: "old change", Status: StatusActive, TokenHash: "old-token", PortMaps: []PortMap{oldRule}},
		{ID: "pending", Status: StatusActive, TokenHash: "pending-token"},
	})
	svc, err := NewService(cfgA)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	kept := &nodeConn{nodeID: "keep", tokenHash: "same-token"}
	changed := &nodeConn{nodeID: "change", tokenHash: "old-token"}
	pending := svc.nodes.byID("pending")
	svc.conns["keep"], svc.conns["change"], svc.connecting["pending"] = kept, changed, pending
	listener := svc.listeners[key]
	if listener == nil || listener.nodeID != "change" {
		t.Fatal("saved port map was not restored without port range configuration")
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
