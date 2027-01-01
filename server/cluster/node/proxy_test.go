package node

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestNodeProxySeparatesUpstreamAuthentication(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/unauthorized":
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
		case "/forbidden":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer upstream.Close()
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", upstream.Listener.Addr().String())
	}
	slot := &channelSlot{}
	proxy := slot.newProxy(transport)

	for path, want := range map[string]int{
		"/unauthorized": http.StatusBadGateway, "/forbidden": http.StatusForbidden, "/healthy": http.StatusOK,
	} {
		res := httptest.NewRecorder()
		proxy.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != want || res.Header().Get("WWW-Authenticate") != "" {
			t.Fatalf("%s returned %d with headers %v, want %d", path, res.Code, res.Header(), want)
		}
	}
	proxy.ErrorHandler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), context.Canceled)
	if got := slot.failures.Load(); got != 1 {
		t.Fatalf("failure count = %d, want 1", got)
	}
}

type failedUpgradeWriter struct {
	*httptest.ResponseRecorder
	bufferSize int
}

func (w failedUpgradeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, peer := net.Pipe()
	_ = peer.Close()
	return conn, bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriterSize(conn, w.bufferSize)), nil
}

func TestProxyUpgradeReportsOnlySuccessfulHandshake(t *testing.T) {
	upgrader := websocket.Upgrader{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		kind, message, err := ws.ReadMessage()
		if err == nil {
			_ = ws.WriteMessage(kind, message)
		}
	}))
	defer upstream.Close()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", upstream.Listener.Addr().String())
	}}
	defer transport.CloseIdleConnections()
	proxy := (&channelSlot{}).newProxy(transport)
	for _, tc := range []struct {
		name   string
		writer http.ResponseWriter
	}{
		{"hijack failure", httptest.NewRecorder()},
		{"write failure", failedUpgradeWriter{httptest.NewRecorder(), 16}},
		{"flush failure", failedUpgradeWriter{httptest.NewRecorder(), 4096}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("Connection", "Upgrade")
			r.Header.Set("Upgrade", "websocket")
			r.Header.Set("Sec-WebSocket-Version", "13")
			r.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			if proxyUpgrade(proxy, tc.writer, r) {
				t.Fatal("reported an upgrade with an unsuccessful handshake")
			}
		})
	}

	result := make(chan bool, 1)
	frontend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		result <- proxyUpgrade(proxy, w, r)
	}))
	defer frontend.Close()
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	ws, _, err := dialer.Dial("ws"+strings.TrimPrefix(frontend.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := ws.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	if _, got, err := ws.ReadMessage(); err != nil || string(got) != "ping" {
		t.Fatalf("proxied message = %q, %v", got, err)
	}
	_ = ws.Close()
	select {
	case upgraded := <-result:
		if !upgraded {
			t.Fatal("did not report the completed handshake")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("proxy did not return after WebSocket closed")
	}
}
