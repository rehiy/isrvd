package agui

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestBuildChatRequestAndContext(t *testing.T) {
	if renderContext(nil) != "" {
		t.Fatal("empty context produced text")
	}
	if got := renderContext([]ContextEntry{{Description: "empty", Value: ""}}); !strings.Contains(got, "上下文信息") {
		t.Fatalf("context with empty value = %q", got)
	}
	input := RunAgentInput{
		ThreadID: "thread", RunID: "run",
		Messages: []Message{
			{Role: "user", Content: "hello"},
			{Role: "assistant", Content: "hi", ToolCalls: []ToolCall{{ID: "call-1", Function: FunctionCall{Name: "lookup", Arguments: "{}"}}}},
			{Role: "tool", Content: "result", ToolCallID: "call-1"},
			{Role: "system", Content: "base"},
		},
		Tools:   []Tool{{Name: "lookup", Description: "find", Parameters: map[string]any{"type": "object"}}},
		Context: []ContextEntry{{Description: "当前页面", Value: "概览"}},
	}
	req := buildChatRequest(input, "gpt-demo")
	if !req.Stream || req.Model != "gpt-demo" || len(req.Messages) != 5 || len(req.Tools) != 1 {
		t.Fatalf("buildChatRequest = %+v", req)
	}
	if req.Messages[1].ToolCalls[0].Function.Name != "lookup" || req.Messages[2].ToolCallID != "call-1" {
		t.Fatalf("tool messages = %+v", req.Messages)
	}
	if req.Messages[4].Role != "system" || !strings.Contains(req.Messages[4].Content, "概览") {
		t.Fatalf("context message = %+v", req.Messages[4])
	}
	if got := buildChatRequest(RunAgentInput{}, ""); got.Model != "" || !got.Stream || got.Messages != nil {
		t.Fatalf("empty request = %+v", got)
	}
}

func TestEncoderWriteBranches(t *testing.T) {
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	if err := enc.Write(Event{Type: RunStarted, ThreadID: "thread", RunID: "run"}); err != nil || !strings.Contains(buf.String(), `"type":"RUN_STARTED"`) {
		t.Fatalf("Encoder.Write = %q, %v", buf.String(), err)
	}
	if err := NewEncoder(failingWriter{}).Write(Event{Type: RunStarted}); err == nil {
		t.Fatal("writer failure ignored")
	}
}

func TestRunSuccessAndErrors(t *testing.T) {
	var authHeader, acceptHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader, acceptHeader = r.Header.Get("Authorization"), r.Header.Get("Accept")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
			"data: [DONE]\n\n"))
	}))
	defer server.Close()
	input := RunAgentInput{ThreadID: "thread", RunID: "run", Messages: []Message{{Role: "user", Content: "hi"}}}
	var out bytes.Buffer
	if err := Run(context.Background(), NewEncoder(&out), input, RunOptions{
		Endpoint: server.URL, Model: "demo", APIKey: "key", Timeout: 5 * time.Second,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if authHeader != "Bearer key" || acceptHeader != "text/event-stream" {
		t.Fatalf("request headers = %q, %q", authHeader, acceptHeader)
	}
	if !strings.Contains(out.String(), "RUN_STARTED") || !strings.Contains(out.String(), "hello") || !strings.Contains(out.String(), "RUN_FINISHED") {
		t.Fatalf("AG-UI events = %q", out.String())
	}
	badStatus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream error"))
	}))
	defer badStatus.Close()
	if err := Run(context.Background(), NewEncoder(&bytes.Buffer{}), input, RunOptions{Endpoint: badStatus.URL}); err == nil || !strings.Contains(err.Error(), "上游 LLM 返回 502") {
		t.Fatalf("bad status = %v", err)
	}
	if err := Run(context.Background(), NewEncoder(&bytes.Buffer{}), input, RunOptions{Endpoint: "://bad"}); err == nil || !strings.Contains(err.Error(), "构造上游请求失败") {
		t.Fatalf("invalid endpoint = %v", err)
	}
	if err := Run(context.Background(), NewEncoder(&bytes.Buffer{}), input, RunOptions{Endpoint: "http://127.0.0.1:1"}); err == nil || !strings.Contains(err.Error(), "请求上游 LLM 失败") {
		t.Fatalf("unreachable endpoint = %v", err)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
	}))
	t.Cleanup(slow.Close)
	if err := Run(context.Background(), NewEncoder(&bytes.Buffer{}), input, RunOptions{Endpoint: slow.URL, Timeout: 30 * time.Millisecond}); err == nil {
		t.Fatal("timeout was not reported")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(cancelled, NewEncoder(&bytes.Buffer{}), input, RunOptions{Endpoint: server.URL}); err == nil {
		t.Fatal("canceled context accepted")
	}
	if err := Run(context.Background(), NewEncoder(failingWriter{}), input, RunOptions{Endpoint: server.URL}); err == nil {
		t.Fatal("encoder failure ignored")
	}
}
