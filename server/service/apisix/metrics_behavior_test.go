package apisix

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
)

func TestMetricsURLBranches(t *testing.T) {
	for _, tt := range []struct {
		name string
		cfg  *config.ApisixConfig
		want string
	}{
		{"nil config", nil, ""},
		{"empty admin", &config.ApisixConfig{}, ""},
		{"explicit metrics url", &config.ApisixConfig{AdminURL: "http://apisix:9180", MetricsURL: "http://metrics:9091/custom"}, "http://metrics:9091/custom"},
		{"derived ipv4", &config.ApisixConfig{AdminURL: "http://127.0.0.1:9180"}, "http://127.0.0.1:9091/apisix/prometheus/metrics"},
		{"derived ipv6", &config.ApisixConfig{AdminURL: "https://[::1]:9180"}, "https://[::1]:9091/apisix/prometheus/metrics"},
		{"invalid url", &config.ApisixConfig{AdminURL: "://broken"}, ""},
		{"no hostname", &config.ApisixConfig{AdminURL: "/relative"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := MetricsURL(tt.cfg); got != tt.want {
				t.Fatalf("MetricsURL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestScrapeMetricsBranches(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/plain;version=0.0.4" {
			t.Errorf("unexpected Accept header: %q", r.Header.Get("Accept"))
		}
		_, _ = w.Write([]byte("apisix_http_status 12\n"))
	}))
	defer upstream.Close()
	text, err := ScrapeMetrics(t.Context(), upstream.URL+"/metrics")
	if err != nil || string(text) != "apisix_http_status 12\n" {
		t.Fatalf("ScrapeMetrics = %q (%v)", text, err)
	}
	if _, err := ScrapeMetrics(t.Context(), "not-a-url"); err == nil || !strings.Contains(err.Error(), "指标端点地址无效") {
		t.Fatalf("invalid url = %v", err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer bad.Close()
	if _, err := ScrapeMetrics(t.Context(), bad.URL); err == nil || !strings.Contains(err.Error(), "状态码") {
		t.Fatalf("bad status = %v", err)
	}
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	if _, err := ScrapeMetrics(t.Context(), closed.URL); err == nil {
		t.Fatal("unreachable endpoint accepted")
	}
}

func TestMetricsStatusAndUpdate(t *testing.T) {
	s, f := newApisixAdminFake(t)
	if enabled, err := s.MetricsStatus(t.Context()); err != nil || enabled {
		t.Fatalf("initial status = %v (%v)", enabled, err)
	}
	if err := s.MetricsUpdate(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if f.savesCount() != 0 || f.globalRuleCount() != 0 {
		t.Fatal("disabling disabled metrics changed global rules")
	}
	if err := s.MetricsUpdate(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	plugins := f.globalRule(metricsRuleID)
	if plugins == nil || !metricsPluginEnabled(plugins) || f.savesCount() != 1 {
		t.Fatalf("enabled plugins = %+v, saves = %d", plugins, f.savesCount())
	}
	if enabled, err := s.MetricsStatus(t.Context()); err != nil || !enabled {
		t.Fatalf("enabled status = %v (%v)", enabled, err)
	}
	if err := s.MetricsUpdate(t.Context(), true); err != nil || f.savesCount() != 1 {
		t.Fatalf("duplicate enable = %v, saves = %d", err, f.savesCount())
	}
	if err := s.MetricsUpdate(t.Context(), false); err != nil || f.globalRuleCount() != 0 {
		t.Fatalf("disable = %v, rules = %d", err, f.globalRuleCount())
	}

	// 自管规则带其他插件时关闭只移除 prometheus，并保留规则。
	f.setGlobalRule(metricsRuleID, map[string]any{
		"prometheus":  map[string]any{"_meta": map[string]any{"disable": false}},
		"limit-count": map[string]any{"count": 1},
	})
	if err := s.MetricsUpdate(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if plugins := f.globalRule(metricsRuleID); plugins == nil || plugins["prometheus"] != nil || plugins["limit-count"] == nil {
		t.Fatalf("partial disable = %+v", plugins)
	}

	// _meta.disable 的启用分支：删除 disable，且空 _meta 被清理。
	f.setGlobalRule(metricsRuleID, map[string]any{"prometheus": map[string]any{"_meta": map[string]any{"disable": true}}})
	if err := s.MetricsUpdate(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if plugin := f.globalRule(metricsRuleID)["prometheus"].(map[string]any); plugin["_meta"] != nil {
		t.Fatalf("_meta was not cleaned: %+v", plugin)
	}
	if !metricsPluginEnabled(f.globalRule(metricsRuleID)) {
		t.Fatal("metrics plugin should be enabled")
	}

	// 第三方规则启用时拒绝关闭，且重复开启不改动。
	f.clearGlobalRule(metricsRuleID)
	f.setGlobalRule("external", map[string]any{"prometheus": map[string]any{"prefer_name": true}})
	if err := s.MetricsUpdate(t.Context(), false); !errors.Is(err, ErrMetricsExternallyManaged) {
		t.Fatalf("external disable = %v", err)
	}
	before := f.savesCount()
	if err := s.MetricsUpdate(t.Context(), true); err != nil || f.savesCount() != before {
		t.Fatalf("external enable = %v, saves = %d", err, f.savesCount())
	}
	if got := metricsPluginEnabled(map[string]any{"prometheus": map[string]any{"_meta": map[string]any{"disable": true}}}); got {
		t.Fatal("disabled plugin reported as enabled")
	}
	if got := metricsPluginEnabled(map[string]any{"prometheus": "invalid"}); !got {
		t.Fatal("non-map prometheus plugin should count as enabled")
	}
}

func TestConsumerKeyRequestAndLocks(t *testing.T) {
	for _, tt := range []struct {
		in      string
		wantErr string
	}{
		{`{"key":"abc","create_only":true}`, ""},
		{`  {"key":"abc","desc":null}  `, ""},
		{`[]`, "invalid json object"},
		{``, "unexpected end of JSON input"},
		{`{"key":"a","createOnly":true}`, "unknown field"},
		{`{"key":"a"} {"key":"b"}`, "after top-level value"},
		{`{"key":123}`, "cannot unmarshal"},
	} {
		t.Run(tt.in, func(t *testing.T) {
			var req ConsumerKeyUpdateRequest
			err := json.Unmarshal([]byte(tt.in), &req)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
	var req ConsumerKeyUpdateRequest
	if err := json.Unmarshal([]byte(`{"key":"rotated","desc":"notes","create_only":true}`), &req); err != nil || req.Key != "rotated" || req.Desc == nil || *req.Desc != "notes" || !req.CreateOnly {
		t.Fatalf("decoded = %+v (%v)", req, err)
	}

	s, f := newApisixAdminFake(t)
	if _, err := s.ConsumerKeyUpdate(t.Context(), "bad name", ConsumerKeyUpdateRequest{Key: "x"}); err == nil {
		t.Fatal("invalid consumer name accepted")
	}
	if _, err := s.ConsumerKeyUpdate(t.Context(), "alice", ConsumerKeyUpdateRequest{Key: "rotated-key"}); err != nil {
		t.Fatal(err)
	}
	consumer := f.consumer("alice")
	if got := consumer["plugins"].(map[string]any)["key-auth"].(map[string]any)["key"]; got != "rotated-key" {
		t.Fatalf("rotated key = %v", got)
	}
	if err := s.ConsumerDelete(t.Context(), "alice"); err == nil || !strings.Contains(err.Error(), "仍被路由授权引用") {
		t.Fatalf("protected consumer delete = %v", err)
	}
	if err := s.ConsumerDelete(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "用户名不能为空") {
		t.Fatalf("empty delete = %v", err)
	}
	if _, err := s.ConsumerCreate(t.Context(), "", "", nil); err == nil {
		t.Fatal("empty consumer create accepted")
	}
	if err := s.ConsumerUpdate(t.Context(), "", "", nil); err == nil {
		t.Fatal("empty consumer update accepted")
	}

	unlock := s.rlockConsumer("alice")
	unlock()
	release := s.lockConsumer("alice")
	release()
	if s.consumerMutex("alice") != s.consumerMutex("alice") {
		t.Fatal("consumerMutex is not stable for the same name")
	}
}

func TestMonitorConverterResetAndIdentity(t *testing.T) {
	converter := NewMonitorConverter(0)
	record := MonitorRecord{Ts: 42, Epoch: "epoch-1"}
	ts, epoch := record.SampleIdentity()
	if ts != 42 || epoch != "epoch-1" {
		t.Fatalf("identity = %d / %q", ts, epoch)
	}
	converter.Reset()
	recordOut, state, err := converter.Sample([]byte("apisix_http_status 12\n"), time.Now())
	if err != nil || recordOut == nil || state == "" {
		t.Fatalf("sample = %+v / %q (%v)", recordOut, state, err)
	}
}

func TestMonitorVersions(t *testing.T) {
	converter := NewMonitorConverter(time.Minute)
	now := time.Now()
	record, state, err := converter.Sample([]byte(`apisix_node_info{hostname="a",version="3.14.0"} 1
apisix_node_info{hostname="b",version="3.13.0"} 1
apisix_node_info{hostname="c",version="3.14.0"} 1
`), now)
	if err != nil || state != "partial" || record == nil || strings.Join(record.Versions, ",") != "3.13.0,3.14.0" {
		t.Fatalf("sample = %+v, %s, %v", record, state, err)
	}
	record, state, err = converter.Sample([]byte(`apisix_node_info{hostname="a"} 1`+"\n"), now.Add(time.Second))
	if err != nil || record != nil || state != "no_metrics" {
		t.Fatalf("old version sample = %+v, %s, %v", record, state, err)
	}
}
