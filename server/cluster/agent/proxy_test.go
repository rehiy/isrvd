package agent

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"testing"

	"isrvd/server/cluster/tunnel"
	"isrvd/server/config"
)

type proxyObservation struct {
	auth, cookie, origin, query, host string
}

func startUpstream(t *testing.T, status int) (*url.URL, <-chan proxyObservation, func()) {
	t.Helper()
	observed := make(chan proxyObservation, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed <- proxyObservation{
			auth: r.Header.Get("Authorization"), cookie: r.Header.Get("Cookie"),
			origin: r.Header.Get("Origin"), query: r.URL.RawQuery, host: r.Host,
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse upstream: %v", err)
	}
	return u, observed, server.Close
}

func TestNewHandlerAgentInfo(t *testing.T) {
	a := New(Options{Version: "1.2.3"})
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tunnel.AgentInfoPath, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var resp tunnel.AgentInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.Success || resp.Payload.Mode != config.ModeAgent || resp.Payload.Version != "1.2.3" {
		t.Fatalf("response = %+v", resp)
	}
	if resp.Payload.Hostname == "" || resp.Payload.OS != runtime.GOOS || resp.Payload.Arch != runtime.GOARCH ||
		len(resp.Payload.Features) != 2 || resp.Payload.Features[1] != tunnel.FeatureChannels || resp.Payload.Features[0] != tunnel.FeaturePortMap {
		t.Fatalf("platform info = %+v", resp.Payload)
	}
}

func TestNewHandlerRejectsOtherPaths(t *testing.T) {
	a := New(Options{})
	for _, path := range []string{"/", "/agent/other", "/agent"} {
		rec := httptest.NewRecorder()
		a.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", path, rec.Code)
		}
	}
}

func TestNewHandlerRewritesProxyRequest(t *testing.T) {
	u, observed, closeUpstream := startUpstream(t, http.StatusOK)
	defer closeUpstream()
	a := New(Options{Upstream: u, Token: func() (string, error) { return "local-token", nil }})
	req := httptest.NewRequest(http.MethodGet, "/api/docker/containers?token=secret&foo=bar", nil)
	req.Header.Set("Authorization", "Bearer user-token")
	req.Header.Set("Cookie", "session=1")
	req.Header.Set("Origin", "https://center.example.invalid")
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"success":true}` {
		t.Fatalf("response = %d, %q", rec.Code, rec.Body.String())
	}
	select {
	case got := <-observed:
		if got.auth != "Bearer local-token" || got.cookie != "" || got.origin != "" {
			t.Fatalf("forwarded headers = %+v", got)
		}
		if got.query != "foo=bar" || got.host == "" {
			t.Fatalf("forwarded query/host = %q, %q", got.query, got.host)
		}
	default:
		t.Fatal("upstream was not called")
	}
}

func TestNewHandlerTokenError(t *testing.T) {
	u, observed, closeUpstream := startUpstream(t, http.StatusOK)
	defer closeUpstream()
	for _, tokenErr := range []error{nil, errors.New("token unavailable")} {
		a := New(Options{Upstream: u, Token: func() (string, error) { return "", tokenErr }})
		rec := httptest.NewRecorder()
		a.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview/bootstrap", nil))
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502", rec.Code)
		}
		select {
		case <-observed:
			t.Fatal("proxy called upstream without a service token")
		default:
		}
	}
}

func TestNewHandlerUpstreamUnavailable(t *testing.T) {
	u, _, closeUpstream := startUpstream(t, http.StatusOK)
	closeUpstream()
	a := New(Options{Upstream: u, Token: func() (string, error) { return "local-token", nil }})
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/docker/containers", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
}
