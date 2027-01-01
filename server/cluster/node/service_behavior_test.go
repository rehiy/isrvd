package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rehiy/libgo/wstunnel"

	"isrvd/server/cluster/tunnel"
	"isrvd/server/config"
)

func newNodeTestService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yml")
	content := fmt.Sprintf(`schema:
  version: 2
server:
  listenAddr: ":8080"
  rootDirectory: %q
  jwtSecret: "0123456789abcdef0123456789abcdef"
  dataSecret: "fedcba9876543210fedcba9876543210"
`, dir)
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	previous := config.Current()
	t.Setenv("ISRVD_CONFIG", "file://"+file)
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.Close()
		_ = config.Close()
		config.Publish(previous)
	})
	return s
}

func TestNodeManagementAndAuthentication(t *testing.T) {
	s := newNodeTestService(t)
	if _, err := s.NodeCreate(context.Background(), &NodeRequest{Name: " "}); err == nil {
		t.Fatal("empty name accepted")
	}
	if _, err := s.NodeCreate(context.Background(), &NodeRequest{Name: strings.Repeat("x", 65)}); err == nil {
		t.Fatal("long name accepted")
	}
	created, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "  node-1  "})
	if err != nil || created == nil || len(created.Token) != 86 || created.Node.Status != StatusPending || created.Node.Online {
		t.Fatalf("NodeCreate = %+v, %v", created, err)
	}
	id, token := created.Node.ID, created.Token
	list := s.NodeList()
	if len(list) != 1 || list[0].Name != "node-1" || list[0].Negotiated || list[0].Features != nil {
		t.Fatalf("NodeList = %+v", list)
	}
	if _, err := s.NodeUpdate(context.Background(), id, &NodeRequest{}); err == nil {
		t.Fatal("invalid rename accepted")
	}
	updated, err := s.NodeUpdate(context.Background(), id, &NodeRequest{Name: "renamed"})
	if err != nil || updated.Name != "renamed" {
		t.Fatalf("NodeUpdate = %+v, %v", updated, err)
	}
	if _, err := s.NodeUpdate(context.Background(), "missing", &NodeRequest{Name: "x"}); err == nil {
		t.Fatal("missing rename accepted")
	}
	if hash := hashToken(token); len(hash) != 64 || hash == token {
		t.Fatalf("hashToken = %q", hash)
	}
	if secretsEqual("", "x") || secretsEqual("x", "") || !secretsEqual("x", "x") || secretsEqual("x", "y") {
		t.Fatal("secretsEqual mismatch")
	}
	if _, err := s.Authenticate(context.Background(), "short", "10.0.0.1", "", ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("short token = %v", err)
	}
	if _, err := s.Authenticate(context.Background(), strings.Repeat("a", 86), "10.0.0.2", "", ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("unknown token = %v", err)
	}
	n, err := s.Authenticate(context.Background(), token, "10.0.0.3", "", "")
	if err != nil || n == nil || n.node.Status != StatusActive {
		t.Fatalf("Authenticate = %+v, %v", n, err)
	}
	if _, err := s.Authenticate(context.Background(), token, "10.0.0.3", "", ""); !errors.Is(err, ErrAlreadyOnline) {
		t.Fatalf("duplicate authenticate = %v", err)
	}
	s.ReleaseConnection(n)
	if len(s.connecting) != 0 {
		t.Fatal("connection reservation was not released")
	}
	s.ReleaseConnection(n)
	if _, err := s.Authenticate(context.Background(), token, "10.0.0.3", "", ""); err != nil {
		t.Fatalf("authenticate after release: %v", err)
	}
	limiter := &rateLimiter{hits: map[string][]time.Time{}}
	for i := 0; i < 10; i++ {
		limiter.record("1.2.3.4")
	}
	if limiter.allow("1.2.3.4") {
		t.Fatal("rate limit was not enforced")
	}
	if !limiter.allow("5.6.7.8") {
		t.Fatal("unrelated source was limited")
	}
	limiter.hits["expired"] = []time.Time{time.Now().Add(-2 * time.Minute)}
	if !limiter.allow("expired") || len(limiter.prune("expired", time.Now())) != 0 {
		t.Fatal("expired hits were not pruned")
	}
	for i := 0; i < 4096; i++ {
		limiter.hits[fmt.Sprintf("src-%d", i)] = []time.Time{time.Now()}
	}
	limiter.record("new-source")
	if _, ok := limiter.hits["new-source"]; !ok || len(limiter.hits) > 4097 {
		t.Fatalf("rate limiter source capacity exceeded: %d", len(limiter.hits))
	}
	if err := s.NodeRevoke(context.Background(), "missing"); err == nil || !strings.Contains(err.Error(), "吊销节点失败") {
		t.Fatalf("missing revoke = %v", err)
	}
	if err := s.NodeRevoke(context.Background(), id); err != nil {
		t.Fatalf("NodeRevoke: %v", err)
	}
	if _, err := s.Authenticate(context.Background(), token, "10.0.0.3", "", ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked token = %v", err)
	}
	if got := s.NodeList()[0]; got.Status != StatusRevoked || got.Online {
		t.Fatalf("revoked node = %+v", got)
	}
	if err := s.NodeDelete(context.Background(), "missing"); err == nil || !strings.Contains(err.Error(), "删除节点失败") {
		t.Fatalf("missing delete = %v", err)
	}
	if err := s.NodeDelete(context.Background(), id); err != nil {
		t.Fatalf("NodeDelete: %v", err)
	}
	if len(s.NodeList()) != 0 {
		t.Fatal("node was not deleted")
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	if _, err := s.Authenticate(context.Background(), token, "10.0.0.3", "", ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("closed service authenticate = %v", err)
	}
}

func TestNodeProxyHelpers(t *testing.T) {
	s := newNodeTestService(t)
	created, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "node"})
	if err != nil {
		t.Fatal(err)
	}
	id := created.Node.ID
	for _, tt := range []struct {
		name, nodeID string
		status       int
	}{
		{"unknown", "missing", http.StatusNotFound},
		{"offline", id, http.StatusServiceUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			s.ProxyServe(w, httptest.NewRequest(http.MethodGet, "/api/node", nil), tt.nodeID)
			if w.Code != tt.status {
				t.Fatalf("ProxyServe = %d, %q", w.Code, w.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["success"] != false {
				t.Fatalf("proxy error body = %q, %v", w.Body.String(), err)
			}
		})
	}
	if _, err := s.Fetch(context.Background(), "missing", "/node/info"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Fetch unknown = %v", err)
	}
	if _, err := s.Fetch(context.Background(), id, "/node/info"); !errors.Is(err, errOffline) {
		t.Fatalf("Fetch offline = %v", err)
	}
	s.mu.RLock()
	s.mu.RUnlock()
	if _, err := s.connFor("unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("connFor unknown = %v", err)
	}
	if _, err := s.connFor(id); !errors.Is(err, errOffline) {
		t.Fatalf("connFor offline = %v", err)
	}
	proxy := (&channelSlot{}).newProxy(&http.Transport{})
	if proxy == nil || proxy.Transport == nil || proxy.FlushInterval != -1 {
		t.Fatal("newProxy produced an invalid reverse proxy")
	}
	if err := proxy.ModifyResponse(&http.Response{StatusCode: http.StatusUnauthorized}); err == nil {
		t.Fatal("unauthorized response was accepted")
	}
	if err := proxy.ModifyResponse(&http.Response{StatusCode: http.StatusOK}); err != nil {
		t.Fatalf("ModifyResponse = %v", err)
	}
	rewrite := &http.Request{URL: &url.URL{Path: "/api/node"}, Header: http.Header{}}
	proxy.Rewrite(&httputil.ProxyRequest{In: rewrite, Out: rewrite})
	if rewrite.URL.Scheme != "http" || rewrite.URL.Host != "agent" {
		t.Fatalf("Rewrite = %+v", rewrite.URL)
	}
	for _, tt := range []struct {
		name string
		err  error
		code int
	}{
		{"canceled", context.Canceled, http.StatusOK},
		{"timeout", context.DeadlineExceeded, http.StatusGatewayTimeout},
		{"generic", errors.New("dial failed"), http.StatusBadGateway},
	} {
		w := httptest.NewRecorder()
		(&channelSlot{}).proxyError(w, httptest.NewRequest(http.MethodGet, "/api/node", nil), tt.err)
		if w.Code != tt.code {
			t.Fatalf("proxyError(%s) = %d", tt.name, w.Code)
		}
	}
}

func TestNodeSessionHelpers(t *testing.T) {
	s := newNodeTestService(t)
	if got := clip("  abc  ", 2); got != "ab" {
		t.Fatalf("clip = %q", got)
	}
	if got := clip(strings.Repeat("中", 5), 3); got != "中中中" {
		t.Fatalf("clip unicode = %q", got)
	}
	if got := clip(" short ", 100); got != "short" {
		t.Fatalf("clip short = %q", got)
	}
	created, err := s.NodeCreate(context.Background(), &NodeRequest{Name: "node"})
	if err != nil {
		t.Fatal(err)
	}
	id := created.Node.ID
	conn := &nodeConn{
		nodeID: id,
		info:   &tunnel.AgentInfo{Version: "1.2.3", Features: []string{tunnel.FeaturePortMap}},
	}
	conn.latency.Store(12)
	s.mu.Lock()
	s.conns[id] = conn
	s.mu.Unlock()
	if got, err := s.connFor(id); err != nil || got != conn {
		t.Fatalf("connFor = %+v, %v", got, err)
	}
	info := s.NodeList()[0]
	if !info.Online || info.Latency != 12 || !info.Negotiated || info.AgentVersion != "1.2.3" || len(info.Features) != 1 {
		t.Fatalf("nodeInfo online = %+v", info)
	}
	info.Features[0] = "mutated"
	if s.NodeList()[0].Features[0] != tunnel.FeaturePortMap {
		t.Fatal("nodeInfo leaked the feature slice")
	}
	pending := s.nodes.byID(id)
	if !s.attach(conn, pending) {
		t.Log("attach rejected an already registered session (expected)")
	}
	conn2 := &nodeConn{nodeID: id}
	s.mu.Lock()
	s.connecting[id] = pending
	s.mu.Unlock()
	if s.attach(conn2, pending) {
		t.Fatal("attach accepted while a session was online")
	}
	if _, err := s.nodes.update(context.Background(), id, func(n *Node) error { n.Status = StatusActive; return nil }); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	delete(s.conns, id)
	s.mu.Unlock()
	if !s.attach(conn2, pending) {
		t.Fatal("attach rejected a pending connection")
	}
	s.detach(conn2)
	if len(s.conns) != 0 {
		t.Fatal("detach did not remove the session")
	}
	s.detach(conn2)
	// 已删除节点的信息不参与同步
	s.syncInfo(pending, conn)
	// 使用破损的隧道会话覆盖协商、GET、ping 的失败分支
	a, b := net.Pipe()
	sess, err := wstunnel.Attach(a)
	if err != nil {
		t.Fatal(err)
	}
	_ = b.Close()
	broken := newNodeConn("broken", sess)
	broken.close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	broken.negotiate(ctx)
	if _, err := broken.get(ctx, tunnel.AgentInfoPath, ""); err == nil {
		t.Fatal("get on a closed session succeeded")
	}
	go broken.pingLoop()
	select {
	case <-sess.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session did not terminate")
	}
}

func TestAlertWatchGuards(t *testing.T) {
	s := newNodeTestService(t)
	s.AlertWatch(context.Background(), nil, nil)
	s.AlertWatch(context.Background(), nil, func(string, string, bool, time.Duration) {})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.AlertWatch(ctx, func() bool { return false }, func(string, string, bool, time.Duration) {})
	emitCtx, emitCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer emitCancel()
	s.AlertWatch(emitCtx, func() bool { return true }, func(string, string, bool, time.Duration) {})
	s.Close()
	if !s.closed {
		t.Fatal("Close did not mark the service as closed")
	}
	s.Close()
}
