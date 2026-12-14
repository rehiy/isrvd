package copilot

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"isrvd/server/config"
	"isrvd/server/i18n"
)

type copilotUpstreamRequest struct {
	auth, model, path string
	stream            bool
}

func publishCopilot(t *testing.T, baseURL, apiKey, model string) {
	t.Helper()
	baseline := config.Current()
	t.Cleanup(func() { config.Publish(baseline) })
	cfg := *baseline
	cfg.Copilot = &config.CopilotConfig{BaseURL: baseURL, APIKey: apiKey, Model: model}
	config.Publish(&cfg)
}

func TestRunAGUIWithFakeUpstream(t *testing.T) {
	requests := make(chan copilotUpstreamRequest, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requests <- copilotUpstreamRequest{
			auth:   r.Header.Get("Authorization"),
			model:  body.Model,
			path:   r.URL.Path,
			stream: body.Stream,
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()
	publishCopilot(t, upstream.URL+"/", "fake-key", "fake-model")

	var out bytes.Buffer
	err := NewService().RunAGUI(t.Context(), &out, AGUIInput{ThreadID: "thread-1", RunID: "run-1"})
	if err != nil {
		t.Fatalf("RunAGUI = %v", err)
	}
	got := <-requests
	if got.auth != "Bearer fake-key" || got.model != "fake-model" || got.path != "/chat/completions" || !got.stream {
		t.Fatalf("upstream request = %+v", got)
	}
	if !strings.Contains(out.String(), "hello") || !strings.Contains(out.String(), "thread-1") {
		t.Fatalf("AG-UI events = %q", out.String())
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	publishCopilot(t, failing.URL, "", "")
	if err := NewService().RunAGUI(t.Context(), &bytes.Buffer{}, AGUIInput{}); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("failing upstream = %v", err)
	}

	ctx := i18n.WithLanguage(t.Context(), i18n.Parse("en"))
	for _, tc := range []struct{ source, want string }{
		{"stream failed", "stream failed"},
		{"请求上游 LLM 失败: connection refused", "request upstream LLM failed: connection refused"},
		{`上游 LLM 未正常结束（finish_reason="length"）`, `upstream LLM did not finish normally (finish_reason=\"length\")`},
	} {
		var events bytes.Buffer
		if err := AGUIErrorWrite(ctx, &events, AGUIInput{ThreadID: "thread-1", RunID: "run-1"}, errors.New(tc.source)); err != nil {
			t.Fatal(err)
		}
		if text := events.String(); !strings.Contains(text, "RUN_ERROR") || !strings.Contains(text, tc.want) || !strings.Contains(text, "run-1") {
			t.Fatalf("RUN_ERROR event = %q, want %q", text, tc.want)
		}
	}
}
