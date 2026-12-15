package node

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"isrvd/server/cluster/tunnel"
)

func TestNodePortMapUpdateValidationBranches(t *testing.T) {
	s := newNodeTestService(t)
	created, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "n1"})
	if err != nil {
		t.Fatal(err)
	}
	id := created.Node.ID
	valid := PortMap{Proto: "tcp", Bind: "127.0.0.1", Listen: 19001, Target: "127.0.0.1:80"}

	if _, err := s.NodePortMapUpdate(context.Background(), id, &PortMapRequest{PortMaps: []PortMap{{Proto: "icmp", Listen: 19001, Target: "127.0.0.1:80"}}}); err == nil {
		t.Fatal("invalid protocol accepted")
	}
	s.listenMu.Lock()
	s.closed = true
	s.listenMu.Unlock()
	if _, err := s.NodePortMapUpdate(context.Background(), id, &PortMapRequest{}); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("closed service = %v", err)
	}
	s.listenMu.Lock()
	s.closed = false
	s.listenMu.Unlock()
	if _, err := s.NodePortMapUpdate(context.Background(), "missing", &PortMapRequest{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown node = %v", err)
	}
	if _, err := s.nodes.update(context.Background(), id, func(n *Node) error { n.Status = StatusRevoked; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NodePortMapUpdate(context.Background(), id, &PortMapRequest{PortMaps: []PortMap{valid}}); err == nil || !strings.Contains(err.Error(), "已吊销") {
		t.Fatalf("revoked node = %v", err)
	}
	if _, err := s.nodes.update(context.Background(), id, func(n *Node) error { n.Status = StatusPending; return nil }); err != nil {
		t.Fatal(err)
	}

	// A negotiated capability list without port mapping support must be rejected.
	s.mu.Lock()
	s.conns[id] = &nodeConn{nodeID: id, info: &tunnel.AgentInfo{Features: []string{"metrics"}}}
	s.mu.Unlock()
	if _, err := s.NodePortMapUpdate(context.Background(), id, &PortMapRequest{PortMaps: []PortMap{valid}}); err == nil || !strings.Contains(err.Error(), "不支持端口转发") {
		t.Fatalf("unsupported agent = %v", err)
	}
	s.mu.Lock()
	delete(s.conns, id)
	s.mu.Unlock()

	// A stored rule on another node with an overlapping key is rejected.
	other, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "n2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.nodes.update(context.Background(), other.Node.ID, func(n *Node) error {
		n.PortMaps = []PortMap{{Proto: "tcp", Bind: "0.0.0.0", Listen: valid.Listen, Target: "127.0.0.1:80"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NodePortMapUpdate(context.Background(), id, &PortMapRequest{PortMaps: []PortMap{valid}}); err == nil || !strings.Contains(err.Error(), "已被节点") {
		t.Fatalf("overlapping node rule = %v", err)
	}
	if _, err := s.nodes.update(context.Background(), other.Node.ID, func(n *Node) error { n.PortMaps = nil; return nil }); err != nil {
		t.Fatal(err)
	}

	// A live listener owned by another node is also rejected.
	key := valid.key()
	s.listenMu.Lock()
	listener := &portListener{nodeID: other.Node.ID, key: key}
	listener.target.Store(new(string))
	s.listeners[key] = listener
	s.listenMu.Unlock()
	if _, err := s.NodePortMapUpdate(context.Background(), id, &PortMapRequest{PortMaps: []PortMap{valid}}); err == nil || !strings.Contains(err.Error(), "已被占用") {
		t.Fatalf("occupied listener = %v", err)
	}
	s.listenMu.Lock()
	delete(s.listeners, key)
	s.listenMu.Unlock()

	// Empty rules reach the successful update path without binding a port.
	if _, err := s.NodePortMapUpdate(context.Background(), id, &PortMapRequest{}); err != nil {
		t.Fatalf("empty rules = %v", err)
	}
}

func TestPortmapRestoreBranches(t *testing.T) {
	s := newNodeTestService(t)
	revoked, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "revoked"})
	if err != nil {
		t.Fatal(err)
	}
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	target := "127.0.0.1:80"
	if _, err := s.nodes.update(context.Background(), revoked.Node.ID, func(n *Node) error {
		n.Status = StatusRevoked
		n.PortMaps = []PortMap{{Proto: "tcp", Bind: "", Listen: port, Target: target}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	active, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.nodes.update(context.Background(), active.Node.ID, func(n *Node) error {
		n.PortMaps = []PortMap{
			{Proto: "tcp", Bind: "", Listen: port + 1, Target: target},
			{Proto: "tcp", Bind: "127.0.0.1", Listen: port, Target: target}, // occupied port
			{Proto: "tcp", Bind: "127.0.0.1", Listen: port + 2, Target: target},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.listenMu.Lock()
	key := PortMap{Proto: "tcp", Bind: "127.0.0.1", Listen: port + 2, Target: target}.key()
	listener := &portListener{nodeID: active.Node.ID, key: key}
	listener.target.Store(new(string))
	s.listeners[key] = listener
	s.listenMu.Unlock()
	s.portmapRestore()
	s.listenMu.Lock()
	delete(s.listeners, key)
	s.listenMu.Unlock()
}
