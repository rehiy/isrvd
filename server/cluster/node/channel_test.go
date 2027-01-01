package node

import (
	"errors"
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
	auth := func(kind, generation string) (*Node, error) {
		return s.AuthenticateChannel(t.Context(), result.Token, "127.0.0.1", kind, generation)
	}
	denied := func(kind, generation string) {
		t.Helper()
		if _, err := auth(kind, generation); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("unexpected authorization: %v", err)
		}
	}
	denied(tunnel.Business, "current")
	if s.NodeList()[0].Status != StatusPending {
		t.Fatal("data activated node")
	}
	n, err := auth("", "")
	if err != nil {
		t.Fatal(err)
	}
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
		s.ReleaseChannel(pending, kind)
	}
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
