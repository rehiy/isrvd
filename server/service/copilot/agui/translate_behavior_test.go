package agui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func runStream(t *testing.T, stream string) (string, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(stream))
	}))
	defer server.Close()
	var out bytes.Buffer
	err := Run(context.Background(), NewEncoder(&out), RunAgentInput{ThreadID: "thread", RunID: "run"},
		RunOptions{Endpoint: server.URL, Timeout: 5 * time.Second})
	return out.String(), err
}

func TestTranslateStreamVariants(t *testing.T) {
	out, err := runStream(t, strings.Join([]string{
		": keep-alive",
		"event: message",
		"data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}",
		"",
		"data: not-json",
		"",
		"data: {\"usage\":{\"total_tokens\":1}}",
		"",
		"data: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}",
		"",
		"data: {\"choices\":[{\"delta\":{}, \"finish_reason\":\"stop\"}]}",
		"",
		"data: [DONE]",
		"",
	}, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"TEXT_MESSAGE_START", "TEXT_MESSAGE_CONTENT", "TEXT_MESSAGE_END", "RUN_FINISHED", "hello"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stream events missing %q: %s", want, out)
		}
	}
	if strings.Count(out, "TEXT_MESSAGE_START") != 1 {
		t.Fatalf("message started more than once: %s", out)
	}
	toolStream, err := runStream(t, strings.Join([]string{
		"data: {\"choices\":[{\"delta\":{\"content\":\"before\"}}]}",
		"",
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call-1\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{\\\"a\\\":\"}}]}}]}",
		"",
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"1}\"}}]}}]}",
		"",
		"data: {\"choices\":[{\"delta\":{}, \"finish_reason\":\"tool_calls\"}]}",
		"",
	}, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"TOOL_CALL_START", "TOOL_CALL_ARGS", "TOOL_CALL_END", "call-1", "lookup", "TEXT_MESSAGE_END"} {
		if !strings.Contains(toolStream, want) {
			t.Fatalf("tool events missing %q: %s", want, toolStream)
		}
	}
	if _, err := runStream(t, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\n"); err == nil || !strings.Contains(err.Error(), "未正常结束") {
		t.Fatalf("abnormal finish = %v", err)
	}
	errorOut, err := runStream(t, "data: {\"error\":{\"message\":\"quota\",\"code\":\"429\"}}\n\n")
	if err != nil || !strings.Contains(errorOut, "RUN_ERROR") || !strings.Contains(errorOut, "quota") {
		t.Fatalf("error chunk = %q, %v", errorOut, err)
	}
	if _, err := runStream(t, "data: "+strings.Repeat("x", 70000)+"\n\n"); err == nil {
		t.Fatal("oversized SSE frame was accepted")
	}
	empty, err := runStream(t, "\n\n: comment\n\n")
	if !errors.Is(err, io.ErrUnexpectedEOF) || !strings.Contains(empty, "RUN_STARTED") || strings.Contains(empty, "RUN_FINISHED") {
		t.Fatalf("empty stream = %q, %v", empty, err)
	}
}

func TestSSEEventSplittingAndPayload(t *testing.T) {
	for _, tt := range []struct {
		input string
		atEOF bool
		want  string
	}{
		{"data: a\n\ndata: b\n\n", false, "data: a"},
		{"data: a\r\n\r\ndata: b\r\n\r\n", false, "data: a"},
		{"data: a\r\rdata: b\r\r", false, "data: a"},
		{"data: tail", true, "data: tail"},
		{"data: partial", false, ""},
	} {
		advance, token, err := splitSSEEvent([]byte(tt.input), tt.atEOF)
		if err != nil {
			t.Fatal(err)
		}
		if string(token) != tt.want {
			t.Fatalf("splitSSEEvent(%q) = %q, want %q (advance %d)", tt.input, token, tt.want, advance)
		}
	}
	if _, token, _ := splitSSEEvent([]byte("data: x\r"), false); token != nil {
		t.Fatal("trailing CR emitted a token")
	}
	if got := ssePayload("event: message\ndata\n: ping\ndata:  one \ndata: two\n"); got != "one \ntwo" {
		t.Fatalf("ssePayload = %q", got)
	}
}

func TestEncoderWriteFailurePaths(t *testing.T) {
	if err := NewEncoder(failingWriter{}).Write(Event{Type: RunStarted}); err == nil {
		t.Fatal("writer failure ignored")
	}
	var buf bytes.Buffer
	enc := NewEncoder(&buf)
	for _, event := range []Event{{Type: RunStarted}, {Type: TextMessageStart}, {Type: TextMessageContent, Delta: "x"}, {Type: TextMessageEnd}, {Type: ToolCallStart}, {Type: ToolCallArgs}, {Type: ToolCallEnd}, {Type: RunFinished}, {Type: RunError, Error: "oops"}} {
		if err := enc.Write(event); err != nil {
			t.Fatalf("Write(%s): %v", event.Type, err)
		}
	}
	for _, want := range []string{"RUN_STARTED", "TEXT_MESSAGE_START", "TEXT_MESSAGE_CONTENT", "TOOL_CALL_START", "RUN_ERROR", "oops"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("encoder output missing %q: %s", want, buf.String())
		}
	}
}
