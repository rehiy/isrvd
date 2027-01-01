package gateway

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"isrvd/server/cluster/node"
	"isrvd/server/cluster/tunnel"
)

// TestChannelIsolation 在 HTTP 劫持前保留底层 TCP 套接字，直接断开指定连接。
func TestChannelIsolation(t *testing.T) {
	g, _, _ := newGatewayFixture(t)
	var sockets sync.Map
	type socketKey struct{}
	handler := Handler(g.Options)
	center := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != tunnel.ConnectPath {
			t.Errorf("unexpected tunnel request path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		kind := r.Header.Get(tunnel.ChannelHeader)
		if kind == "" {
			kind = tunnel.Control
		}
		sockets.Store(kind, r.Context().Value(socketKey{}))
		handler.ServeHTTP(w, r)
	}))
	center.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context { return context.WithValue(ctx, socketKey{}, c) }
	center.Start()
	defer center.Close()
	local := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("hold") {
			<-r.Context().Done()
			return
		}
		if r.URL.Query().Has("bulk") {
			w.Write(make([]byte, 256<<10))
			return
		}
		io.WriteString(w, "ok")
	})
	id := runNode(t, g, center.URL, local)
	target := httptest.NewServer(local)
	defer target.Close()
	business := localRule(t, g, id, target.Listener.Addr().String())
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { g.Nodes.ProxyServe(w, r, id) }))
	defer proxy.Close()
	status := func(kind string) node.ChannelStatus { return g.Nodes.NodeList()[0].Channels[kind] }
	socket := func(kind string) net.Conn { v, _ := sockets.Load(kind); c, _ := v.(net.Conn); return c }
	ready := func() bool {
		return status(tunnel.Interactive).State == "online" && status(tunnel.Business).State == "online"
	}
	waitChannel(t, ready)
	ctrl, file, biz := socket(tunnel.Control), socket(tunnel.Interactive), socket(tunnel.Business)
	t.Logf("path=%s TCP control=%s interactive=%s business=%s", tunnel.ConnectPath, ctrl.RemoteAddr(), file.RemoteAddr(), biz.RemoteAddr())
	if ctrl == file || ctrl == biz || file == biz {
		t.Fatal("shared TCP connection")
	}
	client := http.Client{Timeout: 2 * time.Second}
	check := func(url string, want int) {
		t.Helper()
		resp, err := client.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want || want == http.StatusOK && string(data) != "ok" {
			t.Fatalf("%s: %d %q", url, resp.StatusCode, data)
		}
	}
	control := proxy.URL + "/api/status"
	download := proxy.URL + "/api/filer/download"
	// 合成响应必须从对应 WebSocket 入站，其他连接只允许协议级小报文。
	for kind, address := range map[string]string{tunnel.Control: control, tunnel.Interactive: download, tunnel.Business: business} {
		before := g.Nodes.NodeList()[0].Channels
		resp, err := client.Get(address + "?bulk")
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if err != nil || n != 256<<10 {
			t.Fatalf("payload: %d %v", n, err)
		}
		for k, st := range g.Nodes.NodeList()[0].Channels {
			delta := st.Received - before[k].Received
			t.Logf("request=%s socket=%s received=%d", kind, k, delta)
			if k == kind && delta < uint64(n) || k != kind && delta > 4096 {
				t.Fatalf("unexpected wire bytes: %s %d", k, delta)
			}
		}
	}
	check(control, http.StatusOK)
	check(download, http.StatusOK)
	check(business, http.StatusOK)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for range status(tunnel.Interactive).Limit {
		go func() {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, download+"?hold", nil)
			if res, err := http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
			}
		}()
	}
	waitChannel(t, func() bool { return status(tunnel.Interactive).State == "limited" })
	check(download, http.StatusTooManyRequests)
	check(control, http.StatusOK)
	check(business, http.StatusOK)
	cancel()
	waitChannel(t, func() bool { return status(tunnel.Interactive).Active == 0 })
	check(download, http.StatusOK)
	if duration := os.Getenv("ISRVD_SOAK"); duration != "" {
		d, err := time.ParseDuration(duration)
		if err != nil {
			t.Fatal(err)
		}
		var m runtime.MemStats
		for end := time.Now().Add(d); time.Now().Before(end); {
			for start := time.Now(); time.Since(start) < 31*time.Second; {
				time.Sleep(20 * time.Millisecond)
				check(control, http.StatusOK)
				check(download, http.StatusOK)
				check(business, http.StatusOK)
			}
			socket(tunnel.Interactive).Close()
			waitChannel(t, func() bool { return status(tunnel.Interactive).State == "disconnected" })
			check(control, http.StatusOK)
			check(business, http.StatusOK)
			waitChannel(t, ready)
			runtime.GC()
			runtime.ReadMemStats(&m)
			t.Logf("heap=%d goroutines=%d", m.HeapAlloc, runtime.NumGoroutine())
		}
		file = socket(tunnel.Interactive)
	}
	file.Close()
	waitChannel(t, func() bool { return status(tunnel.Interactive).State == "disconnected" })
	check(download, http.StatusServiceUnavailable)
	check(control, http.StatusOK)
	check(business, http.StatusOK)
	waitChannel(t, ready)
	if socket(tunnel.Control) != ctrl || socket(tunnel.Business) != biz || socket(tunnel.Interactive) == file || status(tunnel.Interactive).RecoveryMS <= 0 {
		t.Fatal("interactive reconnect scope")
	}
	check(download, http.StatusOK)
	file = socket(tunnel.Interactive)
	biz.Close()
	waitChannel(t, func() bool { return status(tunnel.Business).State == "disconnected" })
	if resp, err := client.Get(business); err == nil {
		resp.Body.Close()
		t.Fatal("business fallback")
	}
	check(download, http.StatusOK)
	check(control, http.StatusOK)
	waitChannel(t, ready)
	if socket(tunnel.Control) != ctrl || socket(tunnel.Interactive) != file || socket(tunnel.Business) == biz {
		t.Fatal("business reconnect scope")
	}
	check(business, http.StatusOK)
	ctrl.Close()
	waitChannel(t, func() bool { return !g.Nodes.NodeList()[0].Online })
	check(control, http.StatusServiceUnavailable)
	check(download, http.StatusServiceUnavailable)
	waitChannel(t, ready)
	check(control, http.StatusOK)
	check(download, http.StatusOK)
	check(business, http.StatusOK)
	if _, err := g.Nodes.NodePortMapUpdate(t.Context(), id, &node.PortMapRequest{}); err != nil {
		t.Fatal(err)
	}
	if resp, err := client.Get(business); err == nil {
		resp.Body.Close()
		t.Fatal("revoked rule still reachable")
	}
	if err := g.Nodes.NodeRevoke(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	check(control, http.StatusServiceUnavailable)
	check(download, http.StatusServiceUnavailable)
}
