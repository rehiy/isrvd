package docker

import (
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	pkgDocker "isrvd/pkgs/docker"
)

type fakeReply struct {
	Status int
	Body   string
	Header map[string]string
}

type engineFake struct {
	mu       sync.Mutex
	server   *httptest.Server
	replies  map[string]fakeReply
	fail     map[string]string
	requests []string
}

func newEngineFake(t *testing.T) (*Service, *engineFake) {
	t.Helper()
	f := &engineFake{replies: map[string]fakeReply{}, fail: map[string]string{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	raw, err := pkgDocker.NewDockerService(&pkgDocker.DockerConfig{
		Host:           "tcp://" + strings.TrimPrefix(f.server.URL, "http://"),
		ContainerGuard: selfContainerGuard,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	return &Service{docker: raw}, f
}

func (f *engineFake) reply(method, path, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[method+" "+path] = fakeReply{Status: http.StatusOK, Body: body}
}

func (f *engineFake) replyWith(method, path string, r fakeReply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[method+" "+path] = r
}

func (f *engineFake) errorReply(method, path, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[method+" "+path] = message
}

func (f *engineFake) clearError(method, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.fail, method+" "+path)
}

func (f *engineFake) count(method, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, key := range f.requests {
		if key == method+" "+path {
			n++
		}
	}
	return n
}

func (f *engineFake) serve(w http.ResponseWriter, r *http.Request) {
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
	key := r.Method + " " + path
	f.mu.Lock()
	f.requests = append(f.requests, key)
	message, failing := f.fail[key]
	reply, ok := f.replies[key]
	f.mu.Unlock()
	if failing {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"`+message+`"}`)
		return
	}
	if !ok {
		switch {
		case strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/json"):
			reply = fakeReply{Status: http.StatusOK, Body: `{"GraphDriver":{"Data":{}}}`}
		case strings.HasSuffix(path, "/json") && !strings.HasPrefix(path, "/containers/json"),
			strings.HasPrefix(path, "/networks/"), strings.HasPrefix(path, "/volumes/"):
			reply = fakeReply{Status: http.StatusOK, Body: "{}"}
		case strings.HasPrefix(path, "/volumes"), strings.HasPrefix(path, "/images/json"),
			strings.HasPrefix(path, "/containers/json"), strings.HasPrefix(path, "/networks"),
			strings.HasSuffix(path, "/history"), strings.HasPrefix(path, "/images/search"):
			reply = fakeReply{Status: http.StatusOK, Body: "[]"}
		default:
			reply = fakeReply{Status: http.StatusOK, Body: "{}"}
		}
	}
	for name, value := range reply.Header {
		w.Header().Set(name, value)
	}
	status := reply.Status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, reply.Body)
}

func engineFrame(stream byte, text string) []byte {
	buf := make([]byte, 8+len(text))
	buf[0] = stream
	binary.BigEndian.PutUint32(buf[4:], uint32(len(text)))
	copy(buf[8:], text)
	return buf
}
