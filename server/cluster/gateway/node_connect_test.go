package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"isrvd/server/cluster/node"
	"isrvd/server/cluster/tunnel"
)

func TestNodeConnectRejections(t *testing.T) {
	g, _, _ := newGatewayFixture(t)
	handler := g.nodeConnect()

	call := func(origin, authorization string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, tunnel.ConnectPath, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("https://evil.example.invalid", "Bearer token"); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "浏览器发起") {
		t.Fatalf("origin = %d %q", rec.Code, rec.Body.String())
	}
	if rec := call("", ""); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "节点凭据无效") {
		t.Fatalf("missing token = %d %q", rec.Code, rec.Body.String())
	}
	if rec := call("", "Basic token"); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong auth scheme = %d %q", rec.Code, rec.Body.String())
	}
	if rec := call("", "Bearer short"); rec.Code != http.StatusForbidden {
		t.Fatalf("short token = %d %q", rec.Code, rec.Body.String())
	}
}

func TestNodeConnectWebSocketSession(t *testing.T) {
	g, _, _ := newGatewayFixture(t)
	created, err := g.Nodes.NodeCreate(context.Background(), &node.NodeRequest{Name: "ws-node"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(g.nodeConnect())
	defer server.Close()

	// A second authentication for the same token must be reported as already online.
	req := httptest.NewRequest(http.MethodGet, tunnel.ConnectPath, nil)
	req.Header.Set("Authorization", "Bearer "+created.Token)
	authenticated, err := g.Nodes.Authenticate(context.Background(), created.Token, "10.0.0.2", "", "")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	g.nodeConnect().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("already online = %d %q", rec.Code, rec.Body.String())
	}
	g.Nodes.ReleaseConnection(authenticated)

	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	header := http.Header{"Authorization": []string{"Bearer " + created.Token}}
	ws, resp, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+tunnel.ConnectPath, header)
	if err != nil {
		if resp != nil {
			t.Fatalf("websocket dial = %v (status %d)", err, resp.StatusCode)
		}
		t.Fatalf("websocket dial = %v", err)
	}
	_ = ws.Close()
}

// TestChannelHeaders 要求数据通道类型和会话标识成对出现，拒绝重复头。
func TestChannelHeaders(t *testing.T) {
	g, _, _ := newGatewayFixture(t)
	handler := g.nodeConnect()
	created, err := g.Nodes.NodeCreate(t.Context(), &node.NodeRequest{Name: "header-check"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ kinds, generations []string }{
		{[]string{tunnel.Business}, nil},
		{nil, []string{"old"}},
		{[]string{""}, nil},
		{nil, []string{""}},
		{[]string{""}, []string{""}},
		{[]string{tunnel.Interactive}, []string{""}},
		{[]string{""}, []string{"old"}},
		{[]string{tunnel.Interactive, tunnel.Business}, []string{"old"}},
		{[]string{tunnel.Business}, []string{"old", "new"}},
		{[]string{tunnel.Interactive}, []string{"old"}},
		{[]string{"unknown"}, []string{"old"}},
	} {
		req := httptest.NewRequest(http.MethodGet, tunnel.ConnectPath, nil)
		req.Header.Set("Authorization", "Bearer "+created.Token)
		req.Header[tunnel.ChannelHeader] = tt.kinds
		req.Header[tunnel.GenerationHeader] = tt.generations
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden || g.Nodes.NodeList()[0].Status != node.StatusPending {
			t.Fatalf("headers %+v: %d", tt, w.Code)
		}
	}
}
