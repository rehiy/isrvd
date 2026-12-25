package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"isrvd/server/cluster/node"
	"isrvd/server/config"
)

type gatewayAuditor struct {
	reads   int
	records []struct {
		user, ip string
		status   int
		body     string
	}
}

func (a *gatewayAuditor) BodyRead(r *http.Request) string {
	a.reads++
	return "captured-body"
}

func (a *gatewayAuditor) AuditRecord(_ *http.Request, username, ip string, status int, _ time.Time, body string) {
	a.records = append(a.records, struct {
		user, ip string
		status   int
		body     string
	}{username, ip, status, body})
}

func newGatewayFixture(t *testing.T) (*gateway, *gatewayAuditor, *httptest.Server) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Upstream", "yes")
		w.Header().Set("X-Upstream-Accept", r.Header.Get("Accept"))
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(upstream.Close)
	base, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ISRVD_CONFIG", "file://"+filepath.Join(t.TempDir(), "config.yml"))
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.Close() })
	nodes, err := node.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nodes.Close)
	audit := &gatewayAuditor{}
	keys := []string{"GET /api/docker/container/:id/logs", "GET /api/swarm/service/:id/logs", "GET /api/overview/bootstrap"}
	for _, route := range PermissionRoutes() {
		keys = append(keys, route.Method+" "+route.Path)
	}
	g := &gateway{Options: Options{
		Upstream: base, Nodes: nodes, Audit: audit, UserHeader: "X-User", RouteKeys: keys,
		TrustIdentity:     func(*http.Request) {},
		CredentialHeaders: func() []string { return []string{"X-User", "Authorization"} },
		AllowedOrigins:    func() []string { return []string{"https://allowed.example.invalid"} },
		Authorize: func(r *http.Request, key string) (string, bool, int, error) {
			if r.Header.Get("X-Deny") != "" {
				return "", false, http.StatusForbidden, errors.New("denied fixture")
			}
			if key == "" {
				return "", false, http.StatusForbidden, errors.New("unknown route")
			}
			return "tester", r.Method != http.MethodGet || r.Header.Get("X-Audit") == "1", 0, nil
		},
		Bootstrap: func(*http.Request) (int, []byte, error) {
			return http.StatusOK, []byte(`{"success":true,"payload":{"auth":{"username":"tester"},"probe":{"node":true},"config":{"title":"center"}}}`), nil
		},
	}}
	g.proxy = newUpstreamProxy(base, "X-User")
	g.initPermissions(keys)
	g.mux = g.routes()
	return g, audit, upstream
}

func nodeJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON %q: %v", w.Body.String(), err)
	}
	return body
}

func TestNodeManagementHandlers(t *testing.T) {
	g, _, _ := newGatewayFixture(t)
	w := httptest.NewRecorder()
	g.nodeCreate(w, httptest.NewRequest(http.MethodPost, "/api/node", strings.NewReader(`{"name":"demo"}`)))
	created := nodeJSON(t, w)
	payload, _ := created["payload"].(map[string]any)
	token, _ := payload["token"].(string)
	info, _ := payload["node"].(map[string]any)
	id, _ := info["id"].(string)
	if w.Code != http.StatusOK || token == "" || id == "" {
		t.Fatalf("nodeCreate = %d, %q", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	g.nodeList(w, httptest.NewRequest(http.MethodGet, "/api/node/nodes", nil))
	list, _ := nodeJSON(t, w)["payload"].([]any)
	if len(list) != 1 {
		t.Fatalf("nodeList = %q", w.Body.String())
	}
	for _, tt := range []struct {
		name, method, path, body string
		handler                  http.HandlerFunc
	}{
		{"update", http.MethodPut, "/api/node/" + id, `{"name":"renamed"}`, g.nodeUpdate},
		{"invalid update", http.MethodPut, "/api/node/" + id, `{"name":""}`, g.nodeUpdate},
		{"portmap invalid", http.MethodPut, "/api/node/" + id + "/portmap", `{"expected_portmaps":[]}`, g.nodePortMapUpdate},
		{"portmap legacy", http.MethodPut, "/api/node/" + id + "/portmap", `{"portmaps":[]}`, g.nodePortMapUpdate},
		{"portmap conflict", http.MethodPut, "/api/node/" + id + "/portmap", `{"portmaps":[],"expected_portmaps":[{"proto":"tcp","bind":"127.0.0.1","listen":20000,"target":"127.0.0.1:22"}]}`, g.nodePortMapUpdate},
		{"portmap current", http.MethodPut, "/api/node/" + id + "/portmap", `{"portmaps":[],"expected_portmaps":[]}`, g.nodePortMapUpdate},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			r.SetPathValue("id", id)
			w := httptest.NewRecorder()
			tt.handler(w, r)
			if tt.name == "update" {
				if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "节点更新成功") {
					t.Fatalf("update = %d, %q", w.Code, w.Body.String())
				}
				return
			}
			want := http.StatusOK
			switch tt.name {
			case "invalid update", "portmap invalid":
				want = http.StatusBadRequest
			case "portmap conflict":
				want = http.StatusConflict
			}
			if w.Code != want {
				t.Fatalf("%s = %d, want %d, %q", tt.name, w.Code, want, w.Body.String())
			}
		})
	}
	withID := func(method, path string, h http.HandlerFunc) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	if w := withID(http.MethodPost, "/api/node/"+id+"/revoke", g.nodeRevoke); w.Code != http.StatusOK {
		t.Fatalf("revoke = %d, %q", w.Code, w.Body.String())
	}
	if w := withID(http.MethodPost, "/api/node/"+id+"/revoke", g.nodeRevoke); w.Code != http.StatusOK {
		t.Fatalf("second revoke = %d", w.Code)
	}
	if w := withID(http.MethodDelete, "/api/node/"+id, g.nodeDelete); w.Code != http.StatusOK {
		t.Fatalf("delete = %d, %q", w.Code, w.Body.String())
	}
	if w := withID(http.MethodDelete, "/api/node/"+id, g.nodeDelete); w.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d", w.Code)
	}
	for _, tt := range []struct {
		err  error
		code int
	}{
		{node.ErrNotFound, http.StatusNotFound},
		{node.ErrAlreadyOnline, http.StatusConflict},
		{node.ErrRateLimited, http.StatusTooManyRequests},
		{node.ErrUnauthorized, http.StatusForbidden},
		{errors.New("other"), http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		nodeFail(w, httptest.NewRequest(http.MethodGet, "/", nil), tt.err)
		if w.Code != tt.code {
			t.Fatalf("nodeFail(%v) = %d, want %d", tt.err, w.Code, tt.code)
		}
	}
	w = httptest.NewRecorder()
	reply(w, httptest.NewRequest(http.MethodGet, "/", nil), "message", "data", nil)
	if body := nodeJSON(t, w); body["success"] != true || body["message"] != "message" || body["payload"] != "data" {
		t.Fatalf("success response = %+v", body)
	}
	w = httptest.NewRecorder()
	fail(w, httptest.NewRequest(http.MethodGet, "/", nil), http.StatusTeapot, "message")
	if w.Code != http.StatusTeapot || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("fail = %d, %+v", w.Code, w.Header())
	}
}

func TestAuthorizedAuditAndStatusRecorder(t *testing.T) {
	g, audit, _ := newGatewayFixture(t)
	handler := g.authorized(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("ok"))
	})
	get := httptest.NewRecorder()
	handler(get, httptest.NewRequest(http.MethodGet, "/api/node/nodes", nil))
	if get.Code != http.StatusAccepted || len(audit.records) != 0 {
		t.Fatalf("GET = %d, records %+v", get.Code, audit.records)
	}
	post := httptest.NewRecorder()
	handler(post, httptest.NewRequest(http.MethodPost, "/api/node", strings.NewReader("body")))
	if post.Code != http.StatusAccepted || len(audit.records) != 1 || audit.records[0].user != "tester" || audit.records[0].status != http.StatusAccepted || audit.records[0].body != "captured-body" {
		t.Fatalf("POST = %d, records %+v", post.Code, audit.records)
	}
	ws := httptest.NewRequest(http.MethodGet, "/api/node/nodes", nil)
	ws.Header.Set("Upgrade", "websocket")
	ws.Header.Set("Connection", "Upgrade")
	ws.Header.Set("X-Audit", "1")
	wsRecorder := httptest.NewRecorder()
	g.authorized(func(w http.ResponseWriter, r *http.Request) {})(wsRecorder, ws)
	if audit.reads != 1 || len(audit.records) != 2 || audit.records[1].status != http.StatusOK {
		t.Fatalf("websocket audit = reads %d, records %+v", audit.reads, audit.records)
	}
	denied := httptest.NewRequest(http.MethodGet, "/api/node/nodes", nil)
	denied.Header.Set("X-Deny", "1")
	deniedRecorder := httptest.NewRecorder()
	handler(deniedRecorder, denied)
	if deniedRecorder.Code != http.StatusForbidden || len(audit.records) != 2 {
		t.Fatalf("denied = %d, records %+v", deniedRecorder.Code, audit.records)
	}
	g.Audit = nil
	noAudit := httptest.NewRecorder()
	g.authorized(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })(noAudit, httptest.NewRequest(http.MethodPost, "/api/node", nil))
	if noAudit.Code != http.StatusNoContent {
		t.Fatalf("no auditor = %d", noAudit.Code)
	}
	base := httptest.NewRecorder()
	rec := &statusRecorder{ResponseWriter: base}
	rec.WriteHeader(http.StatusContinue)
	if rec.status != 0 {
		t.Fatalf("1xx status = %d, want ignored", rec.status)
	}
	rec.WriteHeader(http.StatusEarlyHints)
	if rec.status != 0 {
		t.Fatalf("103 status = %d, want ignored", rec.status)
	}
	rec.WriteHeader(http.StatusSwitchingProtocols)
	if rec.status != http.StatusSwitchingProtocols {
		t.Fatalf("101 status = %d", rec.status)
	}
	rec.WriteHeader(http.StatusBadRequest)
	if rec.status != http.StatusSwitchingProtocols {
		t.Fatal("status was overwritten")
	}
	_, _ = rec.Write([]byte("x"))
	if rec.status != http.StatusSwitchingProtocols {
		t.Fatalf("Write changed status to %d", rec.status)
	}
	if rec.Unwrap() == nil {
		t.Fatal("Unwrap returned nil")
	}
	if _, _, err := rec.Hijack(); err == nil {
		t.Fatal("Hijack succeeded on a plain recorder")
	}
	if rec.status != http.StatusSwitchingProtocols {
		t.Fatalf("failed Hijack changed status to %d", rec.status)
	}
}

type hijackRecorder struct {
	*httptest.ResponseRecorder
	conn net.Conn
}

func (r hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return r.conn, bufio.NewReadWriter(bufio.NewReader(r.conn), bufio.NewWriterSize(r.conn, 32)), nil
}

func TestStatusRecorderDoesNotInferUpgradeFromHijack(t *testing.T) {
	front, peer := net.Pipe()
	defer front.Close()
	defer peer.Close()
	r := &statusRecorder{ResponseWriter: hijackRecorder{httptest.NewRecorder(), front}}
	conn, _, err := r.Hijack()
	if err != nil || conn != front || r.status != 0 || !r.hijacked {
		t.Fatalf("after Hijack: conn = %v, status = %d, err = %v", conn, r.status, err)
	}
}

func TestStatusRecorderMarkUpgrade(t *testing.T) {
	rec := &statusRecorder{ResponseWriter: httptest.NewRecorder()}
	rec.MarkUpgrade()
	if rec.status != http.StatusSwitchingProtocols {
		t.Fatalf("marked status = %d, want 101", rec.status)
	}
	written := &statusRecorder{ResponseWriter: httptest.NewRecorder(), status: http.StatusBadGateway}
	written.MarkUpgrade()
	if written.status != http.StatusBadGateway {
		t.Fatalf("marked status overwrote the written status: %d", written.status)
	}
}

func TestNodeForwardCredentialsAndOrigins(t *testing.T) {
	g, _, upstream := newGatewayFixture(t)
	r := httptest.NewRequest(http.MethodGet, "/api/docker/container/x/logs?token=secret&tail=17", nil)
	r.Header.Set("X-User", "tester")
	r.Header.Set("Authorization", "Bearer secret")
	r.Header.Set("Accept", "text/event-stream")
	out := g.withoutCredentials(r)
	if out.Header.Get("X-User") != "" || out.Header.Get("Authorization") != "" || out.Header.Get("Accept") != "text/event-stream" || out.URL.Query().Has("token") || out.URL.Query().Get("tail") != "17" {
		t.Fatalf("withoutCredentials = %+v", out)
	}
	if r.Header.Get("X-User") != "tester" || r.URL.Query().Get("token") != "secret" {
		t.Fatal("original request was modified")
	}
	withHost := httptest.NewRequest(http.MethodGet, "https://center.example.invalid/api/x", nil)
	for _, tt := range []struct {
		name, origin string
		want         bool
	}{
		{"no origin", "", true},
		{"same origin", "https://center.example.invalid", true},
		{"allowed origin", "https://allowed.example.invalid", true},
		{"disallowed origin", "https://evil.example.invalid", false},
		{"invalid origin", "://broken", false},
	} {
		withHost.Header.Set("Origin", tt.origin)
		if got := g.originAllowed(withHost); got != tt.want {
			t.Fatalf("originAllowed(%q) = %v, want %v", tt.origin, got, tt.want)
		}
	}
	g.AllowedOrigins = nil
	withHost.Header.Set("Origin", "https://allowed.example.invalid")
	if g.originAllowed(withHost) {
		t.Fatal("cross-site origin accepted without a whitelist")
	}
	g.AllowedOrigins = func() []string { return nil }
	if g.originAllowed(withHost) {
		t.Fatal("empty whitelist accepted a cross-site origin")
	}
	ws := httptest.NewRequest(http.MethodGet, "/api/docker/container/x/exec", nil)
	ws.Header.Set("Upgrade", "websocket")
	ws.Header.Set("Connection", "Upgrade")
	ws.Header.Set("X-Audit", "1")
	ws.Header.Set("Origin", "https://evil.example.invalid")
	ws.SetPathValue("id", "sample-node")
	denied := httptest.NewRecorder()
	g.nodeForward(denied, ws)
	if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "不允许的跨站来源") {
		t.Fatalf("denied websocket = %d, %q", denied.Code, denied.Body.String())
	}
	ws.Header.Del("Origin")
	allowed := httptest.NewRecorder()
	g.nodeForward(allowed, ws)
	if allowed.Code == http.StatusForbidden {
		t.Fatal("same-origin websocket was rejected")
	}
	// 反代错误分支
	failing := newUpstreamProxy(g.Upstream, g.UserHeader)
	upstream.Close()
	w := httptest.NewRecorder()
	failing.ErrorHandler(w, httptest.NewRequest(http.MethodGet, "/", nil), errors.New("dial failed"))
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "中控 isrvd 不可用") {
		t.Fatalf("proxy error = %d, %q", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	failing.ErrorHandler(w, httptest.NewRequest(http.MethodGet, "/", nil), context.Canceled)
	if w.Code != http.StatusOK {
		t.Fatalf("canceled proxy error = %d", w.Code)
	}
}

func TestGatewayDispatchAndBootstrap(t *testing.T) {
	g, _, _ := newGatewayFixture(t)
	handler := Handler(g.Options)
	for _, tt := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/api/node/nodes", http.StatusOK},
		{http.MethodPost, "/api/node", http.StatusBadRequest},
		{http.MethodGet, "/n/short/api/node/nodes", http.StatusNotFound},
		{http.MethodGet, "/n/short", http.StatusNotFound},
		{http.MethodGet, "/n/short/", http.StatusNotFound},
		{http.MethodGet, "/n/sample-node", http.StatusFound},
		{http.MethodGet, "/n/sample-node/", http.StatusNoContent},
		{http.MethodGet, "/n/sample-node/api/node/nodes", http.StatusOK},
		{http.MethodGet, "/n/sample-node/api/overview/bootstrap", http.StatusOK},
		{http.MethodHead, "/n/sample-node/api/overview/bootstrap", http.StatusNotFound},
		{http.MethodPost, "/n/sample-node/api/overview/bootstrap", http.StatusNotFound},
		{http.MethodGet, "/n/sample-node/api/overview/%62ootstrap", http.StatusOK},
		{http.MethodPost, "/n/sample-node/api/overview/%62ootstrap", http.StatusNotFound},
		{http.MethodGet, "/n/sample-node/api/account/routes", http.StatusNoContent},
		{http.MethodGet, "/n/sample-node/api/docker/container/x/logs", http.StatusNotFound},
		{http.MethodGet, "/anything-else", http.StatusNoContent},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, nil))
			if w.Code != tt.status {
				t.Fatalf("status = %d, want %d, body %q", w.Code, tt.status, w.Body.String())
			}
		})
	}
	const eventStream = "text/event-stream"
	for _, path := range []string{"/api/docker/container/x/logs", "/api/swarm/service/x/logs"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept", eventStream)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if got := w.Header().Get("X-Upstream-Accept"); w.Code != http.StatusNoContent || got != eventStream {
			t.Errorf("%s: status = %d, upstream Accept = %q", path, w.Code, got)
		}
	}
	for _, path := range []string{"/n/short/api?lang=en", "/n/short/api/node/nodes?lang=en"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if body := nodeJSON(t, w); w.Code != http.StatusNotFound || body["success"] != false || body["message"] != "node not found" {
			t.Fatalf("invalid node API = %d, %+v", w.Code, body)
		}
	}
	// 中控启动数据合并：节点不可达时仍保留中控配置
	w := httptest.NewRecorder()
	g.nodeBootstrap(w, httptest.NewRequest(http.MethodGet, "/api/overview/bootstrap", nil), "sample-node")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "center") {
		t.Fatalf("bootstrap = %d, %q", w.Code, w.Body.String())
	}
	if g.mergeBootstrap(context.Background(), "sample-node", []byte("not-json")) != nil {
		t.Fatal("invalid bootstrap JSON was merged")
	}
	if g.mergeBootstrap(context.Background(), "sample-node", []byte(`{"payload":{"auth":{"username":""}}}`)) != nil {
		t.Fatal("unauthenticated bootstrap was merged")
	}
	if merged := g.mergeBootstrap(context.Background(), "sample-node", []byte(`{"payload":{"auth":{"username":"tester"},"probe":{"node":true}}}`)); merged == nil || !strings.Contains(string(merged), `"links":[]`) {
		t.Fatalf("merged bootstrap = %q", merged)
	}
	g.Bootstrap = func(*http.Request) (int, []byte, error) {
		return http.StatusForbidden, nil, errors.New("login required")
	}
	w = httptest.NewRecorder()
	g.nodeBootstrap(w, httptest.NewRequest(http.MethodGet, "/api/overview/bootstrap", nil), "sample-node")
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "login required") {
		t.Fatalf("bootstrap error = %d, %q", w.Code, w.Body.String())
	}
}
