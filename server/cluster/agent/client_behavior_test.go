package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rehiy/libgo/websocket"
	"github.com/rehiy/libgo/wstunnel"

	"isrvd/server/cluster/tunnel"
)

func TestChannelRejectsMismatchedRequests(t *testing.T) {
	a := &Client{handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected local request") })}
	for _, tt := range []struct{ kind, path string }{
		{tunnel.Control, "/api/filer/download"},
		{tunnel.Interactive, "/api/overview/version"},
		{tunnel.Interactive, tunnel.AgentInfoPath},
		{tunnel.Business, "/api/filer/upload"},
		{"unknown", "/api/overview/version"},
	} {
		w := httptest.NewRecorder()
		a.channelHandler(tt.kind, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s %s: %d", tt.kind, tt.path, w.Code)
		}
	}
}

func TestAgentInfoConfirmation(t *testing.T) {
	a := New(Options{})
	for _, tt := range []struct {
		name, kind, method string
		headers            []string
		want               int
	}{
		{"query", tunnel.Control, http.MethodGet, nil, http.StatusOK},
		{"confirm", tunnel.Control, http.MethodGet, []string{"current"}, http.StatusNoContent},
		{"empty", tunnel.Control, http.MethodGet, []string{""}, http.StatusForbidden},
		{"duplicate", tunnel.Control, http.MethodGet, []string{"current", "other"}, http.StatusForbidden},
		{"wrong method", tunnel.Control, http.MethodPost, []string{"current"}, http.StatusForbidden},
		{"wrong channel", tunnel.Interactive, http.MethodGet, []string{"current"}, http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			handler := a.channelHandler(tt.kind, func(generation string) {
				if generation != "current" {
					t.Fatal("unexpected generation")
				}
				calls++
			})
			if tt.kind == tunnel.Interactive {
				handler = a.channelHandler(tt.kind, nil)
			}
			req := httptest.NewRequest(tt.method, tunnel.AgentInfoPath, nil)
			for _, h := range tt.headers {
				req.Header.Add(tunnel.GenerationHeader, h)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tt.want || (calls == 1) != (tt.want == http.StatusNoContent) {
				t.Fatalf("response=%d calls=%d", w.Code, calls)
			}
		})
	}
}

func TestServePortMapTCP(t *testing.T) {
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("echo:" + r.URL.Path))
	}))
	defer echo.Close()
	target := strings.TrimPrefix(echo.URL, "http://")
	stream, center := net.Pipe()
	defer center.Close()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		servePortMap(stream)
	}()
	if err := tunnel.WritePortMapHeader(center, tunnel.TCP, target); err != nil {
		t.Fatal(err)
	}
	req := "GET /hello HTTP/1.1\r\nHost: local\r\nConnection: close\r\n\r\n"
	if _, err := center.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	_ = center.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(center), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "echo:/hello" {
		t.Fatalf("relayed body = %q", body)
	}
	_ = center.Close()
	wg.Wait()
}

func TestServePortMapRejectsInvalidHeaders(t *testing.T) {
	for _, tt := range []struct {
		name string
		head []byte
	}{
		{"empty", nil},
		{"bad magic", []byte{1, 1, 0}},
		{"unknown protocol", []byte{tunnel.PortMapMagic, 9, 0}},
		{"invalid target", append([]byte{tunnel.PortMapMagic, 1, 4}, []byte("oops")...)},
		{"unreachable target", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stream, center := net.Pipe()
			defer center.Close()
			done := make(chan struct{})
			go func() {
				servePortMap(stream)
				close(done)
			}()
			if tt.name == "unreachable target" {
				_ = tunnel.WritePortMapHeader(center, tunnel.TCP, "127.0.0.1:1")
			} else if len(tt.head) > 0 {
				_, _ = center.Write(tt.head)
			}
			_ = center.Close()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("servePortMap did not return")
			}
		})
	}
}

func TestRelayUDPFrames(t *testing.T) {
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		buf := make([]byte, 1024)
		n, addr, err := udp.ReadFrom(buf)
		if err == nil {
			_, _ = udp.WriteTo(append([]byte("pong:"), buf[:n]...), addr)
		}
	}()
	out, err := net.Dial("udp", udp.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stream, center := net.Pipe()
	defer center.Close()
	go relayUDP(stream, out)
	if err := tunnel.WriteUDPFrame(center, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	_ = center.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 65535)
	n, err := tunnel.ReadUDPFrame(center, buf)
	if err != nil || string(buf[:n]) != "pong:ping" {
		t.Fatalf("UDP frame = %q, %v", buf[:n], err)
	}
	_ = center.Close()
	// 无效帧与写入失败时直接退出中继循环
	broken, brokenCenter := net.Pipe()
	go relayUDP(broken, out)
	_, _ = brokenCenter.Write([]byte{0xff, 0xff})
	_ = brokenCenter.Close()
}

func TestRunConnectsCenterAndServesHTTP(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"auth": r.Header.Get("Authorization"), "cookie": r.Header.Get("Cookie"),
			"origin": r.Header.Get("Origin"), "query": r.URL.RawQuery,
		})
	}))
	defer upstream.Close()
	base, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	type observed struct {
		status int
		body   string
		err    error
	}
	results := make(chan observed, 3)
	ws := &websocket.ServerConfig{}
	router := gin.New()
	router.GET(tunnel.ConnectPath, ws.Handler(func(conn *websocket.ServerConn) {
		conn.SetMessageType(websocket.BinaryMessage)
		sess, err := wstunnel.Attach(conn)
		if err != nil {
			results <- observed{err: err}
			return
		}
		defer sess.Close()
		for _, target := range []string{"/api/echo?token=secret&keep=1", tunnel.AgentInfoPath} {
			stream, err := sess.Open()
			if err != nil {
				results <- observed{err: err}
				return
			}
			_, _ = io.WriteString(stream, "GET "+target+" HTTP/1.1\r\nHost: local\r\nCookie: session=1\r\nOrigin: https://center.example.invalid\r\nConnection: close\r\n\r\n")
			_ = stream.SetReadDeadline(time.Now().Add(8 * time.Second))
			resp, err := http.ReadResponse(bufio.NewReader(stream), nil)
			if err != nil {
				results <- observed{err: err}
			} else {
				body, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				results <- observed{status: resp.StatusCode, body: string(body)}
			}
			_ = stream.Close()
		}
		<-sess.Done()
	}))
	center := httptest.NewServer(router)
	defer center.Close()
	client := New(Options{
		CenterURL: center.URL, NodeToken: "node-token", Upstream: base, Version: "test-version",
		Token: func() (string, error) { return "local-token", nil },
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		client.Run(ctx)
		close(done)
	}()
	for i := 0; i < 2; i++ {
		select {
		case got := <-results:
			if got.err != nil || got.status != http.StatusOK {
				t.Fatalf("tunnel response = %+v", got)
			}
			if i == 0 && (!strings.Contains(got.body, "Bearer local-token") || strings.Contains(got.body, "session=1") || strings.Contains(got.body, "center.example.invalid") || strings.Contains(got.body, "token=secret") || !strings.Contains(got.body, "keep=1")) {
				t.Fatalf("forwarded request = %q", got.body)
			}
			if i == 1 && (!strings.Contains(got.body, "test-version") || !strings.Contains(got.body, tunnel.FeaturePortMap)) {
				t.Fatalf("agent info = %q", got.body)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("tunnel response timed out")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
}

func TestRunReturnsOnRejectedToken(t *testing.T) {
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer center.Close()
	client := New(Options{CenterURL: center.URL, NodeToken: "revoked"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		client.Run(ctx)
		close(done)
	}()
	// 拒绝接入时会每分钟重试，取消上下文应让重试等待立即结束
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after cancellation during backoff")
	}
}
