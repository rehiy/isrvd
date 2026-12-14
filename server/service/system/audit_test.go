package system

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"isrvd/server/config"
)

func auditRequest(method, target, contentType, body string) *http.Request {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	return r
}

func TestAuditLogAddAndList(t *testing.T) {
	s := &AuditService{buffer: make([]AuditLog, 0, maxAuditBufferSize)}
	now := time.Now()
	for i := range 3 {
		s.LogAdd(AuditLog{Timestamp: now.Add(time.Duration(i) * time.Second), Username: []string{"alice", "bob", "alice"}[i], URI: "/api/x"})
	}
	list := s.LogList("", 0)
	if len(list) != 3 || list[0].Username != "alice" || list[1].Username != "bob" {
		t.Fatalf("LogList = %+v", list)
	}
	if list := s.LogList("alice", 0); len(list) != 2 {
		t.Fatalf("filtered = %+v", list)
	}
	if list := s.LogList("", 1); len(list) != 1 || list[0].Username != "alice" {
		t.Fatalf("limited = %+v", list)
	}
	for i := range maxAuditBufferSize + 5 {
		s.LogAdd(AuditLog{Username: "flood", URI: "/api/flood", Duration: int64(i)})
	}
	if len(s.LogList("", 0)) != maxAuditBufferSize {
		t.Fatal("buffer exceeded its capacity")
	}
	if got := s.LogList("flood", 1)[0]; got.Duration != int64(maxAuditBufferSize+4) {
		t.Fatalf("newest entry = %+v", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal("Close is not idempotent")
	}
	s.LogAdd(AuditLog{Username: "after-close"})
	if got := s.LogList("after-close", 0); len(got) != 0 {
		t.Fatalf("closed service accepted an entry: %+v", got)
	}
}

func TestAuditRecordAndUsername(t *testing.T) {
	s := &AuditService{}
	start := time.Now().Add(-time.Millisecond)
	const body = `{"username":"bob"}`
	s.AuditRecord(auditRequest(http.MethodPost, "/api/login?token=abc&name=keep", "application/json", ""), "", "127.0.0.1", 0, start, body)
	entry := s.LogList("", 1)[0]
	if entry.Username != "bob" || entry.Body != body || entry.Method != http.MethodPost || entry.StatusCode != http.StatusOK || !entry.Success || entry.URI != "/api/login?token=******&name=keep" {
		t.Fatalf("record = %+v", entry)
	}
	s.AuditRecord(auditRequest(http.MethodGet, "/api/ws", "", ""), "alice", "::1", http.StatusInternalServerError, start, "")
	ws := s.LogList("", 1)[0]
	if ws.Method != http.MethodGet || ws.StatusCode != http.StatusInternalServerError || ws.Success {
		t.Fatalf("failed record = %+v", ws)
	}
	wsReq := auditRequest(http.MethodGet, "/api/ws", "", "")
	wsReq.Header.Set("Upgrade", "WebSocket")
	for _, status := range []int{0, http.StatusOK, http.StatusBadRequest, http.StatusSwitchingProtocols} {
		s.AuditRecord(wsReq, "", "127.0.0.1", status, start, body)
		ws = s.LogList("", 1)[0]
		if ws.Method != "WS" || ws.Body != "" || ws.StatusCode != status || ws.Success != (status == http.StatusSwitchingProtocols) || ws.Username != "bob" {
			t.Fatalf("websocket record for status %d = %+v", status, ws)
		}
	}
	if got := auditUsername("  alice  ", "", wsReq); got != "alice" {
		t.Fatalf("auth username = %q", got)
	}
	if got := auditUsername("", `{"username":"  bob  "}`, wsReq); got != "bob" {
		t.Fatalf("body username = %q", got)
	}
	if got := auditUsername("", `{"username":123}`, wsReq); got == "" {
		t.Fatal("anonymous username should not be empty")
	}
}

func TestAuditBodyRead(t *testing.T) {
	s := &AuditService{}
	for _, tt := range []struct {
		contentType, body, want string
	}{
		{"application/octet-stream", "data", "[Binary Omitted]"},
		{"multipart/form-data; boundary=x", "data", "[Multipart Omitted]"},
		{"text/plain", "data", "[Body Omitted]"},
		{"application/json", `{"password":"secret","name":"alice"}`, `{"name":"alice","password":"[REDACTED]"}`},
		{"application/json", "not-json", "[Invalid JSON Omitted]"},
		{"application/x-www-form-urlencoded", "password=secret&name=alice", "name=alice&password=%5BREDACTED%5D"},
		{"application/x-www-form-urlencoded", "%zz=bad", "[Invalid Form Omitted]"},
	} {
		r := auditRequest(http.MethodPost, "/api/x", tt.contentType, tt.body)
		if got := s.BodyRead(r); got != tt.want {
			t.Fatalf("BodyRead(%q, %q) = %q, want %q", tt.contentType, tt.body, got, tt.want)
		}
	}

	// BodyRead 之后 handler 仍能读到完整请求体。
	payload := `{"jwtSecret":"hidden","name":"alice"}`
	r := auditRequest(http.MethodPost, "/api/x", "application/json", payload)
	masked := s.BodyRead(r)
	if strings.Contains(masked, "hidden") {
		t.Fatalf("secret leaked: %s", masked)
	}
	restored, err := io.ReadAll(r.Body)
	if err != nil || string(restored) != payload {
		t.Fatalf("restored body = %q (%v)", restored, err)
	}
	if err := r.Body.Close(); err != nil {
		t.Fatal(err)
	}
	empty := &http.Request{Header: http.Header{}, Method: http.MethodPost}
	empty.Header.Set("Content-Type", "application/json")
	if got := s.BodyRead(empty); got != "" {
		t.Fatalf("nil body = %q", got)
	}

	large := `{"name":"` + strings.Repeat("x", maxAuditParseSize+1) + `"}`
	if got := s.BodyRead(auditRequest(http.MethodPost, "/api/x", "application/json", large)); got != "[Body Too Large Omitted]" {
		t.Fatalf("oversized parse = %q", got[:min(len(got), 60)])
	}
	badReq := httptest.NewRequest(http.MethodPost, "/api/x", failingBody{})
	badReq.Header.Set("Content-Type", "application/json")
	if got := s.BodyRead(badReq); got != "[Body Read Failed]" {
		t.Fatalf("read failure = %q", got)
	}
	longForm := "note=" + strings.Repeat("v", maxAuditBodySize+100)
	if got := s.BodyRead(auditRequest(http.MethodPost, "/api/x", "application/x-www-form-urlencoded", longForm)); !strings.Contains(got, "Truncated") || len(got) >= maxAuditBodySize {
		t.Fatalf("long form not truncated: %q", got[len(got)-30:])
	}
}

type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (failingBody) Close() error             { return nil }

func TestAuditMaskingHelpers(t *testing.T) {
	for _, tt := range []struct {
		key  string
		want bool
	}{
		{"password", true}, {"PASSWORD", true}, {"jwtSecret", true}, {"client_secret", true},
		{"name", false}, {"", false},
	} {
		if got := isSensitiveField(tt.key); got != tt.want {
			t.Fatalf("isSensitiveField(%q) = %v", tt.key, got)
		}
	}
	for _, tt := range []struct {
		in, want string
	}{
		{"/api/x", "/api/x"},
		{"/api/x?token=abc&name=a", "/api/x?token=******&name=a"},
		{"/api/x?%74oken=abc", "/api/x?%74oken=******"},
		{"/api/x?%zz=abc", "/api/x?%zz=abc"},
		{"/api/x?name=a&name=b", "/api/x?name=a&name=b"},
	} {
		if got := maskSensitiveURI(tt.in); got != tt.want {
			t.Fatalf("maskSensitiveURI(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if got := trimUTF8("中文abc", 6); got != "中文" {
		t.Fatalf("trimUTF8 = %q", got)
	}
	if got := trimUTF8("中文abc", 3); got != "中" {
		t.Fatalf("trimUTF8 mid-rune = %q", got)
	}
	if got := trimUTF8("abc", 10); got != "abc" {
		t.Fatalf("trimUTF8 short = %q", got)
	}
	if got := trimValue("abcdef", 3); got != "abc…[Truncated]" {
		t.Fatalf("trimValue = %q", got)
	}
	if got := trimValue("abc", 3); got != "abc" {
		t.Fatalf("trimValue short = %q", got)
	}

	out := maskSensitiveJSON([]byte(`{"password":"secret","nested":{"apiKey":"k","list":[1,2],"n":9007199254740993}}`))
	var decoded map[string]any
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("masked JSON invalid: %s (%v)", out, err)
	}
	if decoded["password"] != "[REDACTED]" || decoded["nested"].(map[string]any)["apiKey"] != "[REDACTED]" {
		t.Fatalf("masked JSON = %s", out)
	}
	if got := maskSensitiveJSON([]byte("{bad")); got != "[Invalid JSON Omitted]" {
		t.Fatalf("invalid JSON = %q", got)
	}
	big := `{"items":[` + strings.Repeat(`"`+strings.Repeat("x", 700)+`",`, 120) + `"last"]}`
	if got := maskSensitiveJSON([]byte(big)); got == "" || !json.Valid([]byte(got)) {
		t.Fatalf("large JSON masking invalid: %q", got[:min(len(got), 80)])
	}
	if got := maskSensitiveForm("password=a&note=ok"); got != "note=ok&password=%5BREDACTED%5D" {
		t.Fatalf("maskSensitiveForm = %q", got)
	}
	if got := maskSensitiveForm("%zz"); got != "[Invalid Form Omitted]" {
		t.Fatalf("invalid form = %q", got)
	}
	if got := maskValue([]any{1, 2}, 10); len(got.([]any)) != 2 {
		t.Fatalf("maskValue array = %+v", got)
	}
	if got := maskValue(42, 10); got != 42 {
		t.Fatalf("maskValue scalar = %v", got)
	}
}

func TestNewAuditServiceLifecycle(t *testing.T) {
	original := config.Current()
	t.Cleanup(func() { config.Publish(original) })
	snapshot := *original
	server := *original.Server
	server.RootDirectory = t.TempDir()
	snapshot.Server = &server
	config.Publish(&snapshot)

	s := NewAuditService()
	if s == nil || s.buffer == nil {
		t.Fatal("NewAuditService returned a broken service")
	}
	s.LogAdd(AuditLog{Username: "alice", URI: "/api/first"})
	if got := s.LogList("alice", 1); len(got) != 1 {
		t.Fatalf("log list = %+v", got)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close = %v", err)
	}
}
