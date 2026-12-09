package app

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeReply struct {
	body   string
	status int
}

// appCluster 提供一套完整的伪 Caddy / APISIX / Docker(含 Swarm) 服务，
// 让控制器 handler 在测试中能走通真实服务调用的成功分支。
type appCluster struct {
	mu        sync.Mutex
	failAll   bool
	overrides map[string]fakeReply
	requests  []string
	servers   []*httptest.Server
}

func newAppCluster(t *testing.T) *appCluster {
	t.Helper()
	f := &appCluster{overrides: map[string]fakeReply{}}
	for _, kind := range []string{"docker", "caddy", "apisix"} {
		kind := kind
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f.serve(kind, w, r)
		}))
		f.servers = append(f.servers, server)
	}
	t.Cleanup(func() {
		for _, server := range f.servers {
			server.Close()
		}
	})
	return f
}

func (f *appCluster) setFailAll(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failAll = on
}

func (f *appCluster) reply(method, path, body string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.overrides[method+" "+path] = fakeReply{body: body, status: status}
}

func (f *appCluster) serve(kind string, w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		if i := strings.IndexByte(path[1:], '/'); i >= 0 {
			path = path[i+1:]
		}
	}
	key := r.Method + " " + path
	f.mu.Lock()
	f.requests = append(f.requests, kind+" "+key)
	reply, ok := f.overrides[key]
	failing := f.failAll
	f.mu.Unlock()
	if failing && path != "/_ping" && path != "/info" && path != "/config/" && !strings.HasPrefix(path, "/v1.") {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"injected failure"}`)
		return
	}
	if ok {
		if reply.status != 0 {
			w.WriteHeader(reply.status)
		}
		_, _ = io.WriteString(w, reply.body)
		return
	}
	if path == "/_ping" {
		w.Header().Set("API-Version", "1.51")
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodGet {
		_, _ = io.WriteString(w, `{}`)
		return
	}
	body := f.defaultBody(kind, path)
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func (f *appCluster) defaultBody(kind, path string) string {
	switch kind {
	case "docker":
		switch {
		case path == "/info":
			return `{"ID":"fake-daemon","Containers":0,"Swarm":{"NodeID":"fake-node"}}`
		case path == "/swarm":
			return `{"ID":"fake-cluster","JoinTokens":{"Worker":"worker-token","Manager":"manager-token"}}`
		case path == "/version":
			return `{"Version":"28.0.0","ApiVersion":"1.51"}`
		case strings.HasSuffix(path, "/json") && strings.HasPrefix(path, "/containers/"):
			return `{"Id":"sample","Name":"/sample","State":{"Running":true,"Health":{"Status":"healthy"}},"Config":{"Image":"nginx:1","Labels":{}},"HostConfig":{},"NetworkSettings":{"Networks":{}}}`
		case strings.Contains(path, "/logs") || strings.Contains(path, "/archive"):
			return `{}`
		case strings.HasSuffix(path, "/json") || path == "/networks" || path == "/volumes" || path == "/tasks" || path == "/services" || path == "/nodes" || path == "/plugins" || path == "/distribution":
			return `[]`
		case strings.HasSuffix(path, "/stats"):
			return `{}`
		default:
			return `{}`
		}
	case "caddy":
		if strings.HasSuffix(path, "/metrics") || path == "/metrics" {
			return "caddy_runtime_info 1\n"
		}
		return `{}`
	default:
		if strings.Contains(path, "/prometheus/metrics") {
			return "apisix_http_status 1\n"
		}
		return `{"list":[]}`
	}
}

func (f *appCluster) yaml() string {
	return fmt.Sprintf(`docker:
  host: %q
  containerRoot: %q
caddy:
  adminUrl: %q
apisix:
  adminUrl: %q
  adminKey: "fake-admin-key"
`, strings.Replace(f.servers[0].URL, "http://", "tcp://", 1), "/tmp/isrvd-container-root", f.servers[1].URL, f.servers[2].URL)
}
