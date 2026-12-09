package caddy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type adminCall struct {
	method, path, body, contentType, ifMatch string
}

func adminFixture(t *testing.T, status int, response string, etag string) (*Client, *[]adminCall) {
	t.Helper()
	calls := &[]adminCall{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, adminCall{
			method: r.Method, path: r.URL.EscapedPath(), body: string(body),
			contentType: r.Header.Get("Content-Type"), ifMatch: r.Header.Get("If-Match"),
		})
		w.Header().Set("ETag", etag)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(upstream.Close)
	return NewClient(upstream.URL + "/"), calls
}

func TestNewClientDefaultsAndHTTPError(t *testing.T) {
	if got := NewClient(""); got.baseURL != defaultBaseURL || got.httpClient.Timeout != defaultTimeout {
		t.Fatalf("default client = %+v", got)
	}
	if got := NewClient("http://caddy:2019///").baseURL; got != "http://caddy:2019" {
		t.Fatalf("trimmed baseURL = %q", got)
	}
	err := &HTTPError{Method: http.MethodGet, Path: "/config/", StatusCode: 502, Body: "bad gateway"}
	if got := err.Error(); got != "caddy GET /config/ 状态码 502: bad gateway" {
		t.Fatalf("HTTPError = %q", got)
	}
}

func TestConfigLoadRawAndReadPaths(t *testing.T) {
	c, calls := adminFixture(t, http.StatusOK, `{"apps":{"http":{"servers":{"srv":{"listen":[":80"]}}}},"custom":{"keep":true}}`, "etag-1")
	if err := c.ConfigLoadRaw(t.Context(), []byte(`{"admin":{}}`)); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0].method != http.MethodPost || (*calls)[0].path != "/load" || (*calls)[0].body != `{"admin":{}}` || (*calls)[0].contentType != ctJSON {
		t.Fatalf("load call = %+v", (*calls)[0])
	}

	cfg, err := c.ConfigAll(t.Context())
	if err != nil || cfg.Apps == nil || cfg.Extras["custom"] == nil {
		t.Fatalf("ConfigAll = %+v (%v)", cfg, err)
	}
	raw, err := c.ConfigRaw(t.Context(), "/apps/http/servers/srv 1/")
	if err != nil || string(raw) == "" {
		t.Fatalf("ConfigRaw = %q (%v)", raw, err)
	}
	last := (*calls)[len(*calls)-1]
	if last.path != "/config/apps/http/servers/srv%201" || last.method != http.MethodGet {
		t.Fatalf("escaped config path = %+v", last)
	}
	if raw, err := c.ConfigRaw(t.Context(), ""); err != nil || !strings.Contains(string(raw), "custom") {
		t.Fatalf("root config = %q (%v)", raw, err)
	}
}

func TestDecodeConfig(t *testing.T) {
	for _, tt := range []struct {
		in, want string
	}{
		{"", "{}"}, {"  \n ", "{}"}, {"null", "{}"}, {"  null  ", "{}"},
	} {
		cfg, err := decodeConfig([]byte(tt.in))
		if err != nil {
			t.Fatalf("decodeConfig(%q): %v", tt.in, err)
		}
		out, err := json.Marshal(cfg)
		if err != nil || string(out) != tt.want {
			t.Fatalf("decodeConfig(%q) = %s (%v)", tt.in, out, err)
		}
	}
	if _, err := decodeConfig([]byte("{broken")); err == nil || !strings.Contains(err.Error(), "解析 caddy 配置失败") {
		t.Fatalf("malformed config error = %v", err)
	}
}

func TestConfigMutateSuccessAndConflict(t *testing.T) {
	var status atomic.Int64
	var calls []adminCall
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, adminCall{method: r.Method, path: r.URL.Path, body: string(body), ifMatch: r.Header.Get("If-Match")})
		if r.Method == http.MethodGet {
			w.Header().Set("ETag", "v1")
			_, _ = io.WriteString(w, `{"admin":{"disabled":false},"extra":{"x":1}}`)
			return
		}
		if status.Load() == http.StatusPreconditionFailed {
			w.WriteHeader(http.StatusPreconditionFailed)
			_, _ = io.WriteString(w, "stale")
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	c := NewClient(upstream.URL)

	mutated := false
	err := c.ConfigMutate(t.Context(), func(cfg *Config) error {
		mutated = true
		if cfg.Admin == nil || cfg.Extras["extra"] == nil {
			return errors.New("配置未正确解析")
		}
		cfg.Admin.Disabled = true
		return nil
	})
	if err != nil || !mutated || len(calls) != 2 {
		t.Fatalf("mutate = %v, calls = %+v", err, calls)
	}
	if calls[0].method != http.MethodGet || calls[0].path != rootConfigPath || calls[1].method != http.MethodPost || calls[1].ifMatch != "v1" || !strings.Contains(calls[1].body, `"disabled":true`) || !strings.Contains(calls[1].body, `"extra":`) {
		t.Fatalf("mutate calls = %+v", calls)
	}

	calls = nil
	if err := c.ConfigMutate(t.Context(), func(*Config) error { return errors.New("拒绝提交") }); err == nil || err.Error() != "拒绝提交" || len(calls) != 1 {
		t.Fatalf("fn error should skip POST: %v, calls = %+v", err, calls)
	}
	calls = nil
	status.Store(http.StatusPreconditionFailed)
	if err := c.ConfigMutate(t.Context(), func(*Config) error { return nil }); !errors.Is(err, ErrConfigChanged) {
		t.Fatalf("conflict error = %v", err)
	}
	if len(calls) != 2 || calls[1].ifMatch != "v1" {
		t.Fatalf("conflict calls = %+v", calls)
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		t.Fatal("ErrConfigChanged should replace the HTTP error")
	}
}

func TestConfigMutateValidationErrors(t *testing.T) {
	c, calls := adminFixture(t, http.StatusOK, `{"admin":{}}`, "")
	if err := c.ConfigMutate(t.Context(), func(*Config) error { return nil }); err == nil || !strings.Contains(err.Error(), "未返回配置版本") || len(*calls) != 1 {
		t.Fatalf("missing etag = %v, calls = %+v", err, *calls)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("ETag", "v1")
			_, _ = io.WriteString(w, "{broken")
			return
		}
		t.Error("POST should not be reached")
	}))
	defer upstream.Close()
	if err := NewClient(upstream.URL).ConfigMutate(t.Context(), func(*Config) error { return nil }); err == nil || !strings.Contains(err.Error(), "解析 caddy 配置失败") {
		t.Fatalf("decode error = %v", err)
	}
	bad, _ := adminFixture(t, http.StatusOK, `{"admin":{}}`, "v1")
	if err := bad.ConfigMutate(t.Context(), func(cfg *Config) error {
		cfg.ID = ID(`"broken`)
		return nil
	}); err == nil || !strings.Contains(err.Error(), "序列化 caddy 配置失败") {
		t.Fatalf("marshal error = %v", err)
	}
}

func TestClientDoErrors(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "upstream down")
	}))
	defer upstream.Close()
	c := NewClient(upstream.URL)
	_, _, err := c.do(t.Context(), http.MethodGet, "/config/", nil, "")
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusBadGateway || httpErr.Body != "upstream down" || httpErr.Method != http.MethodGet || httpErr.Path != "/config/" {
		t.Fatalf("HTTPError = %+v (%v)", httpErr, err)
	}
	if err := c.ConfigLoadRaw(t.Context(), []byte("{}")); !errors.As(err, &httpErr) {
		t.Fatalf("ConfigLoadRaw should propagate HTTPError: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := c.do(ctx, http.MethodGet, "/config/", nil, ""); err == nil {
		t.Fatal("canceled request should fail")
	}
	if _, err := c.ConfigAll(t.Context()); !errors.As(err, &httpErr) {
		t.Fatalf("ConfigAll should propagate HTTPError: %v", err)
	}
	c.httpClient.Transport = errorTransport{}
	if _, _, err := c.do(t.Context(), http.MethodPost, "/load", []byte("{}"), "v1"); err == nil {
		t.Fatal("transport error should be returned")
	}
}

type errorTransport struct{}

func (errorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("transport unavailable")
}
