package apisix

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type apisixFailingBody struct{}

func (apisixFailingBody) Read([]byte) (int, error) { return 0, errors.New("body read failed") }
func (apisixFailingBody) Close() error             { return nil }

type apisixBodyErrorTransport struct{}

func (apisixBodyErrorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: apisixFailingBody{}, Header: http.Header{}}, nil
}

func TestApisixClientRequestBranches(t *testing.T) {
	client := NewClient("://broken", "")
	if _, err := client.doRequest(t.Context(), http.MethodGet, "/routes", nil); err == nil || !strings.Contains(err.Error(), "创建请求失败") {
		t.Fatalf("invalid base URL = %v", err)
	}
	client = NewClient("http://127.0.0.1:1", "")
	client.httpClient.Transport = apisixBodyErrorTransport{}
	if _, err := client.doRequest(t.Context(), http.MethodGet, "/routes", nil); err == nil || !strings.Contains(err.Error(), "body read failed") {
		t.Fatalf("unreadable body = %v", err)
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "not json")
	}))
	defer upstream.Close()
	client = NewClient(upstream.URL, "")
	if _, err := client.RouteList(t.Context()); err == nil || !strings.Contains(err.Error(), "解析路由列表失败") {
		t.Fatalf("invalid JSON = %v", err)
	}
}

func TestApisixAuthInspectFailureBranches(t *testing.T) {
	f := newRouteFixture(t, http.StatusBadRequest)
	ctx := t.Context()
	for _, tt := range []struct {
		name string
		call func() error
	}{
		{"route update read", func() error { _, err := f.client.RouteUpdate(ctx, "1", Route{Name: "x"}); return err }},
		{"whitelist inspect", func() error { _, err := f.client.RouteWhitelistInspect(ctx); return err }},
		{"plugin config inspect", func() error { _, err := f.client.RouteAuthInspect(ctx, &Route{PluginConfigID: "pc-1"}); return err }},
		{"service inspect", func() error { _, err := f.client.RouteAuthInspect(ctx, &Route{ServiceID: "svc-1"}); return err }},
		{"plugin catalog", func() error { _, err := f.client.RouteAuthInspect(ctx, &Route{}); return err }},
		{"consumer list", func() error { _, err := f.client.ConsumerList(ctx); return err }},
		{"plugin list", func() error { _, err := f.client.PluginList(ctx); return err }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if err == nil || !strings.Contains(err.Error(), "400") {
				t.Fatalf("injected 400 failure = %v", err)
			}
		})
	}
}

func TestApisixPluginHelperBranches(t *testing.T) {
	for _, plugins := range []map[string]any{
		{"consumer-restriction": "not a map"},
		{"consumer-restriction": map[string]any{"whitelist": "not a list"}},
	} {
		if got := pluginConsumerRestrictionWhitelist(plugins); len(got) != 0 {
			t.Fatalf("whitelist = %v", got)
		}
	}
	if got := buildPluginConfigBody(PluginConfig{Desc: "notes", Plugins: map[string]any{"limit-count": map[string]any{}}}); got["desc"] != "notes" || got["plugins"] == nil {
		t.Fatalf("plugin config body = %+v", got)
	}
}

func TestApisixConsumerKeyMalformedAuth(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"value":{"username":"alice","plugins":{"key-auth":"invalid"}}}`)
	}))
	defer upstream.Close()
	client := NewClient(upstream.URL, "")
	if _, err := client.ConsumerKeyInspect(t.Context(), "alice"); !errors.Is(err, ErrConsumerResponseInvalid) {
		t.Fatalf("malformed key-auth plugin = %v", err)
	}
}
