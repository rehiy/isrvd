package node

import (
	"context"
	"errors"
	"io"
	"net"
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

func TestNodeRestoresOnlyExplicitPortMapBinds(t *testing.T) {
	initNodeTestConfig(t)
	root := t.TempDir()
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
	ts, err := config.OpenDataAt[[]*Node](nodeListFile, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := ts.Set(context.Background(), []*Node{
		{ID: "stored-node", Status: StatusActive, PortMaps: []PortMap{oldRule, legacyRule}},
	}); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	if svc.listeners[legacyRule.key()] != nil {
		t.Fatal("saved rule without an explicit bind was enabled")
	}
	snapshot := svc.nodeInfo(svc.nodes.byID("stored-node")).PortMaps
	if len(snapshot) != 1 || snapshot[0] != oldRule {
		t.Fatalf("only explicitly configured rules should be editable: %+v", snapshot)
	}
	listener := svc.listeners[key]
	if listener == nil || listener.nodeID != "stored-node" {
		t.Fatal("saved port map did not restore a loopback listener")
	}
	if _, err := svc.NodePortMapUpdate(context.Background(), "stored-node", &PortMapRequest{PortMaps: []PortMap{}, ExpectedPortMaps: snapshot}); err != nil {
		t.Fatalf("update using visible snapshot: %v", err)
	}
	if len(svc.nodes.byID("stored-node").PortMaps) != 0 || svc.listeners[key] != nil {
		t.Fatal("clear must remove both visible and disabled rules")
	}
	if _, err := svc.NodePortMapUpdate(context.Background(), "stored-node", &PortMapRequest{PortMaps: []PortMap{}, ExpectedPortMaps: snapshot}); !errors.Is(err, ErrPortMapConflict) {
		t.Fatalf("stale snapshot: %v", err)
	}
}

func TestNodePortMapRebindRollsBackListener(t *testing.T) {
	initNodeTestConfig(t)
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	node, err := svc.NodeCreate(context.Background(), &NodeRequest{Name: "rebind"})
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
		_, err := svc.NodePortMapUpdate(context.Background(), id, &PortMapRequest{PortMaps: rules})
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
			if _, err := ts.Get(context.Background()); err != nil {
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
				_, err := svc.NodePortMapUpdate(context.Background(), "node", &PortMapRequest{PortMaps: []PortMap{rule}})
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
