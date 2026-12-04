package node

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"isrvd/pkgs/cstore"
	"isrvd/server/cluster/tunnel"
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
	oldRule := PortMap{Proto: tunnel.TCP, Bind: "127.0.0.1", Listen: probe.Addr().(*net.TCPAddr).Port, Target: "127.0.0.1:80"}
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}
	key := oldRule.key()
	legacyRule := oldRule
	legacyRule.Bind = ""
	legacyRule.Proto = tunnel.UDP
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
		{ID: "change", Name: "old change", Status: StatusActive, TokenHash: "old-token", PortMaps: []PortMap{oldRule, legacyRule}},
		{ID: "pending", Status: StatusActive, TokenHash: "pending-token"},
	})
	svc, err := NewService(cfgA)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	if svc.listeners[legacyRule.key()] != nil {
		t.Fatal("saved rule without an explicit bind was enabled")
	}
	if rules := svc.nodeInfo(svc.nodes.byID("change")).PortMaps; len(rules) != 1 || rules[0] != oldRule {
		t.Fatalf("only explicitly configured rules should be editable: %+v", rules)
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
	if err := svc.ApplyRoot(rootB); err == nil {
		t.Fatal("malformed node file should reject reconfiguration")
	}
	if svc.nodes.root != rootA || svc.conns["change"] != changed || svc.connecting["pending"] != pending || svc.listeners[key] != listener || listener.closed {
		t.Fatal("failed application detached existing service state")
	}
	if err := os.Remove(pathB); err != nil {
		t.Fatal(err)
	}
	legacyRule.Proto = oldRule.Proto
	seed(rootB, []*Node{
		{ID: "keep", Name: "new keep", Status: StatusActive, TokenHash: "same-token"},
		{ID: "change", Name: "new change", Status: StatusActive, TokenHash: "new-token", PortMaps: []PortMap{legacyRule}},
		{ID: "pending", Status: StatusActive, TokenHash: "changed-pending-token"},
	})
	if err := svc.ApplyRoot(rootB); err != nil {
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
	if err := svc.ApplyRoot(rootA); err != nil {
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
	original := PortMap{Proto: tunnel.TCP, Bind: "127.0.0.1", Listen: probe.Addr().(*net.TCPAddr).Port, Target: "127.0.0.1:80"}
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

type pendingPortMapStore struct {
	cstore.Store
	saving  chan struct{}
	resume  chan struct{}
	saveErr error
}

func (s *pendingPortMapStore) Get(string) ([]byte, error) { return nil, nil }

func (s *pendingPortMapStore) CheckAndSet(string, []byte, []byte) error {
	close(s.saving)
	<-s.resume
	return s.saveErr
}

func TestNodePortMapWaitsForPersistence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		saveErr error
	}{
		{name: "commit"},
		{name: "rollback", saveErr: errors.New("write failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &pendingPortMapStore{saving: make(chan struct{}), resume: make(chan struct{}), saveErr: tc.saveErr}
			ts := cstore.NewTypedWith[[]*Node](backend, nodeListFile)
			if _, err := ts.Get(); err != nil {
				t.Fatal(err)
			}
			svc := &Service{
				nodes:     &nodeStore{ts: ts, items: []*Node{{ID: "node", Status: StatusActive}}},
				listeners: make(map[portKey]*portListener),
			}
			t.Cleanup(svc.Close)
			resume := sync.OnceFunc(func() { close(backend.resume) })
			t.Cleanup(resume)

			probe, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			rule := PortMap{Proto: tunnel.TCP, Bind: "127.0.0.1", Listen: probe.Addr().(*net.TCPAddr).Port, Target: "127.0.0.1:80"}
			if err := probe.Close(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := svc.NodePortMapUpdate("node", &PortMapRequest{PortMaps: []PortMap{rule}})
				done <- err
			}()
			select {
			case <-backend.saving:
			case err := <-done:
				t.Fatalf("update did not reach persistence: %v", err)
			case <-time.After(3 * time.Second):
				t.Fatal("update did not reach persistence")
			}
			addr := rule.key().address()
			client, err := net.DialTimeout("tcp4", addr, time.Second)
			if err != nil {
				t.Fatalf("port was not reserved before saving: %v", err)
			}
			defer client.Close()

			var readByte [1]byte
			if err := client.SetReadDeadline(time.Now().Add(150 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			var readErr net.Error
			// An active forwarder would accept the connection and close it because the node is offline.
			if _, err := client.Read(readByte[:]); !errors.As(err, &readErr) || !readErr.Timeout() {
				t.Fatalf("listener handled traffic before persistence completed: %v", err)
			}

			resume()
			if err := <-done; !errors.Is(err, tc.saveErr) {
				t.Fatalf("save outcome: got %v, want %v", err, tc.saveErr)
			}
			if tc.saveErr != nil {
				probe, err := net.Listen("tcp4", addr)
				if err != nil {
					t.Fatalf("failed save did not release the port: %v", err)
				}
				probe.Close()
				if svc.listeners[rule.key()] != nil || len(svc.nodes.byID("node").PortMaps) != 0 {
					t.Fatal("failed save installed a rule")
				}
				return
			}
			if err := client.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := client.Read(readByte[:]); !errors.Is(err, io.EOF) {
				t.Fatalf("listener did not handle the connection after saving: %v", err)
			}
		})
	}
}
