package gateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"isrvd/server/cluster/node"
)

func TestGatewayDispatchUsesCanonicalRouteKeys(t *testing.T) {
	const nodeListKey = "GET /api/node/nodes"
	const nodeUpdateKey = "PUT /api/node/:id"
	const portMapKey = "PUT /api/node/:id/portmap"
	const dockerLogsKey = "GET /api/docker/container/:id/logs"
	const swarmLogsKey = "GET /api/swarm/service/:id/logs"
	const monitorKey = "GET /api/monitor/host"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(upstream.Close)
	base, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	var matched string
	authorized := 0
	bootstrap := 0
	routeKeys := []string{dockerLogsKey, swarmLogsKey, monitorKey, "GET /api/account/routes", "GET /api/copilot/chat", "GET /api/overview/bootstrap"}
	for _, route := range PermissionRoutes() {
		routeKeys = append(routeKeys, route.Method+" "+route.Path)
	}
	handler := Handler(Options{
		Upstream:      base,
		RouteKeys:     routeKeys,
		TrustIdentity: func(*http.Request) {},
		Authorize: func(_ *http.Request, key string) (string, bool, int, error) {
			matched = key
			authorized++
			return "", false, http.StatusUnauthorized, errors.New("unauthenticated fixture")
		},
		Bootstrap: func(*http.Request) (int, []byte, error) {
			bootstrap++
			return http.StatusOK, []byte(`{"success":true,"payload":{"auth":{"username":""}}}`), nil
		},
	})
	for _, tt := range []struct {
		method, path, key string
		status            int
	}{
		{http.MethodGet, "/api/node/nodes", nodeListKey, http.StatusUnauthorized},
		{http.MethodPut, "/api/node/sample-node", nodeUpdateKey, http.StatusUnauthorized},
		{http.MethodPut, "/n/sample-node/api/node/sample-node/portmap", portMapKey, http.StatusUnauthorized},
		{http.MethodGet, "/n/sample-node/api/docker/container/sample/logs", dockerLogsKey, http.StatusUnauthorized},
		{http.MethodGet, "/n/sample-node/api/swarm/service/sample/logs", swarmLogsKey, http.StatusUnauthorized},
		{http.MethodHead, "/n/sample-node/api/docker/container/sample/logs", "", http.StatusUnauthorized},
		{http.MethodGet, "/n/sample-node/api/monitor/host", monitorKey, http.StatusUnauthorized},
		{http.MethodGet, "/n/sample-node/api/account/routes", "", http.StatusNoContent},
		{http.MethodGet, "/n/sample-node/api/copilot/chat", "", http.StatusNoContent},
		{http.MethodGet, "/n/sample-node/api/overview/bootstrap", "", http.StatusOK},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			matched = ""
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, nil))
			if w.Code != tt.status || matched != tt.key {
				t.Fatalf("response = %d, route key = %q", w.Code, matched)
			}
		})
	}
	if authorized != 7 || bootstrap != 1 {
		t.Fatalf("authorization calls = %d, bootstrap calls = %d", authorized, bootstrap)
	}
}

func TestDecodeNodeBody(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		status int
		want   string
	}{
		{"one object", "{\"name\":\"demo\"}", http.StatusOK, "demo"},
		{"whitespace suffix", " \n{\"name\":\"demo\"}\n \t", http.StatusOK, "demo"},
		{"multiple JSON values", "{\"name\":\"demo\"}{\"name\":\"other\"}", http.StatusBadRequest, ""},
		{"trailing garbage", "{\"name\":\"demo\"}garbage", http.StatusBadRequest, ""},
		{"partial JSON", "{\"name\":", http.StatusBadRequest, ""},
		{"empty body", "", http.StatusBadRequest, ""},
		{"exceeds limit after JSON", "{\"name\":\"demo\"}" + strings.Repeat(" ", 1<<20), http.StatusRequestEntityTooLarge, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/node", strings.NewReader(tt.body))
			w := httptest.NewRecorder()
			var value node.NodeRequest
			ok := decode(w, req, &value)
			if ok != (tt.status == http.StatusOK) {
				t.Fatalf("decode success=%v, expected status=%d, body=%s", ok, tt.status, w.Body.String())
			}
			if w.Code != tt.status {
				t.Fatalf("status=%d, want=%d, body=%s", w.Code, tt.status, w.Body.String())
			}
			if ok && value.Name != tt.want {
				t.Fatalf("name=%q, want=%q", value.Name, tt.want)
			}
		})
	}
}
