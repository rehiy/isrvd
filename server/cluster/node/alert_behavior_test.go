package node

import (
	"context"
	"testing"
	"time"
)

func TestAlertWatchFirstIteration(t *testing.T) {
	s := newNodeTestService(t)
	offline, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	online, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "online"})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.nodes.update(context.Background(), offline.Node.ID, func(n *Node) error {
		n.Status = StatusActive
		n.TokenHash = hashToken("offline-token")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.nodes.update(context.Background(), online.Node.ID, func(n *Node) error {
		n.Status = StatusActive
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.nodes.update(context.Background(), pending.Node.ID, func(n *Node) error {
		n.Status = StatusPending
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	s.mu.Lock()
	s.conns[online.Node.ID] = &nodeConn{nodeID: online.Node.ID}
	s.mu.Unlock()

	emits := 0
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	s.AlertWatch(ctx, func() bool { return true }, func(id, name string, recovered bool, offline time.Duration) {
		emits++
	})
	if emits != 0 {
		t.Fatalf("unexpected alerts on first iteration: %d", emits)
	}
}
