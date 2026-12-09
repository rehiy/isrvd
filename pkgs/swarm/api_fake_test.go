package swarm

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/docker/docker/client"
)

type swarmRequest struct {
	Method string
	Path   string
	Query  string
	Body   string
}

type swarmReply struct {
	Status int
	Body   string
}

type swarmDaemonFake struct {
	t       *testing.T
	server  *httptest.Server
	mu      sync.Mutex
	request []swarmRequest
	replies map[string]swarmReply
	queue   map[string][]swarmReply
	fall    swarmReply
}

func newSwarmDaemonFake(t *testing.T) (*SwarmService, *swarmDaemonFake) {
	t.Helper()
	f := &swarmDaemonFake{
		t:       t,
		replies: map[string]swarmReply{},
		queue:   map[string][]swarmReply{},
		fall:    swarmReply{Status: http.StatusOK, Body: "{}"},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	cli, err := client.NewClientWithOpts(
		client.WithHost("tcp://"+strings.TrimPrefix(f.server.URL, "http://")),
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	return NewSwarmService(cli, func(string) string { return "auth" }), f
}

func (f *swarmDaemonFake) reply(method, path string, r swarmReply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[method+" "+path] = r
}

func (f *swarmDaemonFake) errorReply(method, path, message string) {
	f.reply(method, path, swarmReply{Status: http.StatusInternalServerError, Body: `{"message":"` + message + `"}`})
}

func (f *swarmDaemonFake) queueReplies(method, path string, replies ...swarmReply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue[method+" "+path] = append(f.queue[method+" "+path], replies...)
}

func (f *swarmDaemonFake) requests(method, path string) []swarmRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []swarmRequest
	for _, r := range f.request {
		if r.Method == method && (path == "" || r.Path == path) {
			out = append(out, r)
		}
	}
	return out
}

func (f *swarmDaemonFake) last(method, path string) swarmRequest {
	all := f.requests(method, path)
	if len(all) == 0 {
		f.t.Fatalf("no %s %s request recorded", method, path)
	}
	return all[len(all)-1]
}

func (f *swarmDaemonFake) serveHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		if i := strings.IndexByte(path[1:], '/'); i >= 0 {
			path = path[i+1:]
		}
	}
	if path == "/_ping" {
		w.Header().Set("API-Version", "1.44")
		w.Header().Set("OSType", "linux")
		w.WriteHeader(http.StatusOK)
		return
	}
	var body string
	if r.Body != nil {
		data, err := io.ReadAll(r.Body)
		if err == nil {
			body = string(data)
		}
	}
	key := r.Method + " " + path
	f.mu.Lock()
	f.request = append(f.request, swarmRequest{Method: r.Method, Path: path, Query: r.URL.RawQuery, Body: body})
	reply, ok := f.replies[key]
	if len(f.queue[key]) > 0 {
		reply, f.queue[key] = f.queue[key][0], f.queue[key][1:]
		ok = true
	}
	if !ok {
		reply = f.fall
	}
	f.mu.Unlock()
	status := reply.Status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, reply.Body)
}
