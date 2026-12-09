package docker

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type dockerRequest struct {
	Method string
	Path   string
	Query  string
	Body   string
	Header http.Header
}

type fakeReply struct {
	Status int
	Body   string
	Header map[string]string
}

// dockerDaemonFake 是最小 Docker Engine API 伪服务端，只负责返回调用方配置的响应并记录请求。
type dockerDaemonFake struct {
	t       *testing.T
	server  *httptest.Server
	mu      sync.Mutex
	request []dockerRequest
	replies map[string]fakeReply
	fall    fakeReply

	execPayload  []byte
	execStatus   int
	inspectQueue []fakeReply
}

func (f *dockerDaemonFake) queueExecInspects(replies ...fakeReply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inspectQueue = append(f.inspectQueue, replies...)
}

func stdcopyFrame(stream byte, text string) []byte {
	buf := make([]byte, 8+len(text))
	buf[0] = stream
	binary.BigEndian.PutUint32(buf[4:], uint32(len(text)))
	copy(buf[8:], text)
	return buf
}

func (f *dockerDaemonFake) upgrade(payload []byte, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execPayload, f.execStatus = payload, status
}

func newDockerDaemonFake(t *testing.T) (*DockerService, *dockerDaemonFake) {
	t.Helper()
	f := &dockerDaemonFake{
		t:       t,
		replies: make(map[string]fakeReply),
		fall:    fakeReply{Status: http.StatusOK, Body: "{}"},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	s, err := NewDockerService(&DockerConfig{Host: "tcp://" + strings.TrimPrefix(f.server.URL, "http://")})
	if err != nil {
		t.Fatalf("NewDockerService: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, f
}

func (f *dockerDaemonFake) reply(method, path string, r fakeReply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[method+" "+path] = r
}

func (f *dockerDaemonFake) fallback(r fakeReply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fall = r
}

func (f *dockerDaemonFake) errorReply(method, path, message string) {
	f.reply(method, path, fakeReply{Status: http.StatusInternalServerError, Body: `{"message":"` + message + `"}`})
}

func (f *dockerDaemonFake) requests(method, path string) []dockerRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []dockerRequest
	for _, r := range f.request {
		if r.Method == method && (path == "" || r.Path == path) {
			out = append(out, r)
		}
	}
	return out
}

func (f *dockerDaemonFake) last(method, path string) dockerRequest {
	all := f.requests(method, path)
	if len(all) == 0 {
		f.t.Fatalf("no %s %s request recorded", method, path)
	}
	return all[len(all)-1]
}

func keepConnectionOpen(conn net.Conn, rw *bufio.ReadWriter) error {
	_ = conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	var buf [64]byte
	_, err := rw.Read(buf[:])
	return err
}

func (f *dockerDaemonFake) serveHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") || strings.HasPrefix(path, "/v") && len(path) > 2 && path[2] >= '0' && path[2] <= '9' {
		if i := strings.IndexByte(path[1:], '/'); i >= 0 {
			path = path[i+1:]
		}
	}
	if path == "/_ping" {
		w.Header().Set("API-Version", "1.44")
		w.Header().Set("OSType", "linux")
		w.Header().Set("Docker-Experimental", "false")
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Header.Get("Upgrade") == "tcp" {
		f.mu.Lock()
		payload, status := f.execPayload, f.execStatus
		f.request = append(f.request, dockerRequest{
			Method: r.Method, Path: path, Query: r.URL.RawQuery, Header: r.Header.Clone(),
		})
		f.mu.Unlock()
		if status != 0 && status != http.StatusSwitchingProtocols {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"upgrade failed"}`)
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		if len(payload) > 0 {
			_, _ = rw.Write(payload)
		}
		_ = rw.Flush()
		_ = keepConnectionOpen(conn, rw)
		return
	}
	var body string
	if r.Body != nil {
		data, err := io.ReadAll(r.Body)
		if err == nil {
			body = string(data)
		}
	}
	f.mu.Lock()
	f.request = append(f.request, dockerRequest{
		Method: r.Method, Path: path, Query: r.URL.RawQuery, Body: body, Header: r.Header.Clone(),
	})
	reply, ok := f.replies[r.Method+" "+path]
	if !ok {
		reply = f.fall
	}
	if path == "/exec/exec-1/json" && len(f.inspectQueue) > 0 {
		reply = f.inspectQueue[0]
		f.inspectQueue = f.inspectQueue[1:]
	}
	f.mu.Unlock()
	for key, value := range reply.Header {
		w.Header().Set(key, value)
	}
	status := reply.Status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, reply.Body)
}
