package gateway

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"isrvd/server/cluster/agent"
	"isrvd/server/cluster/node"
	"isrvd/server/cluster/tunnel"
)

func waitChannel(t *testing.T, ready func() bool) {
	t.Helper()
	for end := time.Now().Add(12 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ready() {
			return
		}
	}
	t.Fatal("channel timeout")
}

func runNode(t *testing.T, g *gateway, center string, upstream http.Handler) (string, string) {
	t.Helper()
	local := httptest.NewServer(upstream)
	t.Cleanup(local.Close)
	u, _ := url.Parse(local.URL)
	created, err := g.Nodes.NodeCreate(t.Context(), &node.NodeRequest{Name: "loopback"})
	if err != nil {
		t.Fatal(err)
	}
	client := agent.New(agent.Options{CenterURL: center, NodeToken: created.Token, Upstream: u, Token: func() (string, error) { return "synthetic", nil }})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); client.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitChannel(t, func() bool {
		channels := g.Nodes.NodeList()[0].Channels
		return channels[tunnel.Control].State == "online" &&
			channels[tunnel.Interactive].State == "online" &&
			channels[tunnel.Business].State == "online"
	})
	return created.Node.ID, local.Listener.Addr().String()
}

func localRule(t *testing.T, g *gateway, id, target string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().(*net.TCPAddr)
	l.Close()
	_, err = g.Nodes.NodePortMapUpdate(t.Context(), id, &node.PortMapRequest{PortMaps: []node.PortMap{{Proto: "tcp", Bind: "127.0.0.1", Listen: addr.Port, Target: target}}})
	if err != nil {
		t.Fatal(err)
	}
	return "http://" + addr.String()
}

// TestChannelLoad 在空载、交互文件和业务负载下采样控制面延迟。
func TestChannelLoad(t *testing.T) {
	if os.Getenv("ISRVD_LOAD") == "" {
		t.Skip("set ISRVD_LOAD=1")
	}
	g, _, _ := newGatewayFixture(t)
	center := httptest.NewServer(g.nodeConnect())
	defer center.Close()
	var bytes atomic.Int64
	var streams atomic.Int64
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/status" {
			w.WriteHeader(http.StatusOK)
			return
		}
		block := make([]byte, 65536)
		if r.URL.Path == "/api/docker/container/test/logs" {
			block = block[:1024]
		}
		streams.Add(1)
		defer streams.Add(-1)
		for r.Context().Err() == nil {
			n, err := w.Write(block)
			if err != nil {
				return
			}
			bytes.Add(int64(n))
			w.(http.Flusher).Flush()
			time.Sleep(time.Millisecond)
		}
	})
	id, target := runNode(t, g, center.URL, handler)
	business := localRule(t, g, id, target)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { g.Nodes.ProxyServe(w, r, id) }))
	defer proxy.Close()
	for _, load := range []string{"idle", "file+logs", "business"} {
		t.Run(load, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			var wg sync.WaitGroup
			defer wg.Wait()
			defer cancel()
			bytes.Store(0)
			var urls []string
			switch load {
			case "file+logs":
				urls = []string{proxy.URL + "/api/filer/download", proxy.URL + "/api/docker/container/test/logs"}
			case "business":
				urls = []string{business, business}
			}
			for _, u := range urls {
				wg.Go(func() {
					req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						if ctx.Err() == nil {
							t.Error(err)
						}
						return
					}
					defer resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						t.Error(resp.StatusCode)
						return
					}
					io.Copy(io.Discard, resp.Body)
				})
			}
			waitChannel(t, func() bool { return streams.Load() == int64(len(urls)) })
			client := http.Client{Timeout: time.Second}
			var samples []time.Duration
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			start := m.TotalAlloc
			for range 500 {
				before := time.Now()
				resp, err := client.Get(proxy.URL + "/api/status")
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Fatal(resp.StatusCode)
				}
				samples = append(samples, time.Since(before))
				time.Sleep(2 * time.Millisecond)
			}
			runtime.ReadMemStats(&m)
			slices.Sort(samples)
			t.Logf("%s P95=%v P99=%v success=%d/500 bytes=%d allocated=%d goroutines=%d", load, samples[474], samples[494], len(samples), bytes.Load(), m.TotalAlloc-start, runtime.NumGoroutine())
			if samples[474] > 3*time.Millisecond || samples[494] > 8*time.Millisecond {
				t.Error("control latency above local baseline budget")
			}
			if streams.Load() != int64(len(urls)) {
				t.Fatal("load interrupted")
			}
			cancel()
			wg.Wait()
			waitChannel(t, func() bool { return streams.Load() == 0 })
		})
	}
}
