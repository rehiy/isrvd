package node

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"isrvd/server/cluster/tunnel"
)

func TestChannelAuthorization(t *testing.T) {
	s := newNodeTestService(t)
	result, err := s.NodeCreate(t.Context(), &NodeRequest{Name: "channel-test"})
	if err != nil {
		t.Fatal(err)
	}
	auth := func(kind, generation string) (*Handshake, error) {
		return s.Authenticate(t.Context(), result.Token, "127.0.0.1", kind, generation)
	}
	denied := func(kind, generation string) {
		t.Helper()
		if _, err := auth(kind, generation); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("unexpected authorization: %v", err)
		}
	}
	denied("", "current")
	denied(tunnel.Business, "current")
	if s.NodeList()[0].Status != StatusPending {
		t.Fatal("data activated node")
	}
	control, err := auth("", "")
	if err != nil {
		t.Fatal(err)
	}
	n := control.node
	parent := &nodeConn{nodeID: n.ID, generation: "current", info: &tunnel.AgentInfo{Features: []string{tunnel.FeaturePortMap, tunnel.FeatureChannels}}}
	if !s.attach(parent, n) {
		t.Fatal("control attach")
	}
	denied("other", "current")
	denied(tunnel.Interactive, "")
	denied(tunnel.Business, "previous")
	for _, kind := range []string{tunnel.Interactive, tunnel.Business} {
		pending, err := auth(kind, "current")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := auth(kind, "current"); !errors.Is(err, ErrAlreadyOnline) {
			t.Fatal("duplicate accepted")
		}
		s.ReleaseConnection(pending)
	}
	old, err := auth(tunnel.Interactive, "current")
	if err != nil {
		t.Fatal(err)
	}
	s.detach(parent)
	next, err := auth("", "")
	if err != nil {
		t.Fatal(err)
	}
	replacement := &nodeConn{nodeID: n.ID, generation: "next", info: parent.info}
	if !s.attach(replacement, next.node) {
		t.Fatal("replacement control attach")
	}
	denied(tunnel.Interactive, "current")
	fresh, err := auth(tunnel.Interactive, "next")
	if err != nil {
		t.Fatal(err)
	}
	// 模拟旧连接的 WebSocket 升级迟于新控制连接的握手完成。
	stale, peer := net.Pipe()
	defer peer.Close()
	s.Serve(t.Context(), stale, "127.0.0.1", old)
	if old.slot.current.Load() != nil || fresh.slot.current.Load() != nil {
		t.Fatal("stale connection attached")
	}
	s.ReleaseConnection(old)
	if _, err := auth(tunnel.Interactive, "next"); !errors.Is(err, ErrAlreadyOnline) {
		t.Fatal("old cleanup released new reservation")
	}
	s.ReleaseConnection(fresh)
	if err := s.NodeDelete(t.Context(), n.ID); err != nil {
		t.Fatal(err)
	}
	denied(tunnel.Business, "current")
}

func TestLegacyControlOnly(t *testing.T) {
	s := newNodeTestService(t)
	n := activeNode(t, s, "legacy")
	c := &nodeConn{nodeID: n.ID, info: &tunnel.AgentInfo{Features: []string{tunnel.FeaturePortMap}}}
	if !s.attach(c, n) {
		t.Fatal("attach")
	}
	for _, kind := range []string{tunnel.Interactive, tunnel.Business} {
		if s.NodeList()[0].Channels[kind].State != "unsupported" {
			t.Fatal("legacy capability")
		}
	}
	w := httptest.NewRecorder()
	s.ProxyServe(w, httptest.NewRequest(http.MethodGet, "/api/filer/download", nil), n.ID)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatal(w.Code)
	}
}

// TestFetchSharesControlBudget 验证内部启动信息读取不能绕过控制面并发预算。
func TestFetchSharesControlBudget(t *testing.T) {
	s := newNodeTestService(t)
	n := activeNode(t, s, "control-budget")
	c := &nodeConn{nodeID: n.ID}
	c.control.limit = 1
	if !s.attach(c, n) {
		t.Fatal("attach")
	}
	if !c.control.acquire() {
		t.Fatal("reserve")
	}
	if _, err := s.Fetch(t.Context(), n.ID, "/api/overview/bootstrap"); err == nil {
		t.Fatal("fetch exceeded control budget")
	}
	if c.control.active.Load() != 1 || c.control.rejected.Load() != 1 {
		t.Fatal("incorrect quota counters")
	}
	c.control.active.Add(-1)
}
