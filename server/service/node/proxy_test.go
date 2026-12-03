package node

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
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
	proxy := newProxy(transport)

	for path, want := range map[string]int{
		"/unauthorized": http.StatusBadGateway, "/forbidden": http.StatusForbidden, "/healthy": http.StatusOK,
	} {
		res := httptest.NewRecorder()
		proxy.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != want || res.Header().Get("WWW-Authenticate") != "" {
			t.Fatalf("%s returned %d with headers %v, want %d", path, res.Code, res.Header(), want)
		}
	}
}
