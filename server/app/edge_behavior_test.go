package app

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"isrvd/server/service/apisix"
	"isrvd/server/service/caddy"
	"isrvd/server/service/system"
)

func TestAppAuditDelegation(t *testing.T) {
	initAppConfig(t)
	audit := system.NewAuditService()
	t.Cleanup(func() { _ = audit.Close() })
	app := &App{serviceGeneration: &serviceGeneration{auditSvc: audit}}
	req := httptest.NewRequest(http.MethodPost, "/api/node", strings.NewReader(`{"key":"value"}`))
	req.Header.Set("Content-Type", "application/json")
	if got := app.BodyRead(req); got != `{"key":"[REDACTED]"}` {
		t.Fatalf("BodyRead = %q", got)
	}
	if restored, err := io.ReadAll(req.Body); err != nil || string(restored) != `{"key":"value"}` {
		t.Fatalf("restored body = %q, %v", restored, err)
	}
	binary := httptest.NewRequest(http.MethodPost, "/api/node", nil)
	binary.Header.Set("Content-Type", "application/octet-stream")
	if got := app.BodyRead(binary); got != "[Binary Omitted]" {
		t.Fatalf("binary body = %q", got)
	}
	multipart := httptest.NewRequest(http.MethodPost, "/api/node", nil)
	multipart.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	if got := app.BodyRead(multipart); got != "[Multipart Omitted]" {
		t.Fatalf("multipart body = %q", got)
	}
	app.AuditRecord(req, "tester", "127.0.0.1", http.StatusOK, time.Now(), "request-body")
	empty := &App{serviceGeneration: &serviceGeneration{}}
	if empty.BodyRead(req) != "" {
		t.Fatal("nil audit service returned a body")
	}
	empty.AuditRecord(req, "tester", "127.0.0.1", http.StatusOK, time.Now(), "")
}

func TestDownloadResponseHelpers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	writer := &downloadWriter{dst: &bytes.Buffer{}, remaining: 0}
	if _, err := writer.Write([]byte("x")); !errors.Is(err, io.EOF) {
		t.Fatalf("exhausted writer = %v", err)
	}
	writer.remaining = 2
	if n, err := writer.Write([]byte("abcd")); n != 2 || !errors.Is(err, io.EOF) || writer.remaining != 0 {
		t.Fatalf("bounded write = %d, %v, %d", n, err, writer.remaining)
	}
	var buf bytes.Buffer
	if err := copyDownload(&buf, bytes.NewBufferString("abc"), 3); err != nil || buf.String() != "abc" {
		t.Fatalf("copyDownload writerTo = %q, %v", buf.String(), err)
	}
	buf.Reset()
	if err := copyDownload(&buf, bytes.NewBufferString("abcdef"), 3); err != nil || buf.String() != "abc" {
		t.Fatalf("copyDownload insufficient = %q, %v", buf.String(), err)
	}
	buf.Reset()
	if err := copyDownload(&buf, strings.NewReader("abc"), 4); err == nil {
		t.Fatal("short reader accepted")
	}
	buf.Reset()
	if err := copyDownload(&buf, strings.NewReader(""), 0); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/download", nil)
	respondFileDownload(ctx, "report.txt", io.NopCloser(strings.NewReader("content")), 7, http.StatusBadGateway)
	if rec.Code != http.StatusOK || rec.Body.String() != "content" || rec.Header().Get("Content-Length") != strconv.Itoa(7) || !strings.Contains(rec.Header().Get("Content-Disposition"), "report.txt") {
		t.Fatalf("download = %d, %q, %+v", rec.Code, rec.Body.String(), rec.Header())
	}
	rec = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/download", nil)
	respondFileDownload(ctx, "", io.NopCloser(strings.NewReader("")), 3, http.StatusBadGateway)
	if rec.Code != http.StatusBadGateway || rec.Header().Get("Content-Length") != "" {
		t.Fatalf("interrupted download = %d, %+v", rec.Code, rec.Header())
	}
}

func TestRouteKeysAndMetricsResponse(t *testing.T) {
	app := &App{
		routeIndex: map[string]Route{"GET /api/b": {}, "POST /api/a": {}},
		options:    StartOptions{PermissionRoutes: []Route{{Key: "GET /api/external"}}},
	}
	keys := app.RouteKeys()
	if len(keys) != 3 || keys[0] != "GET /api/b" || keys[1] != "GET /api/external" || keys[2] != "POST /api/a" {
		t.Fatalf("RouteKeys = %+v", keys)
	}
	gin.SetMode(gin.TestMode)
	conflictErr := errors.New("conflict")
	for _, tt := range []struct {
		err      error
		enabled  bool
		conflict error
		status   int
	}{
		{err: nil, enabled: true, status: http.StatusOK},
		{err: nil, enabled: false, status: http.StatusOK},
		{err: errors.New("failed"), status: http.StatusBadGateway},
		{err: conflictErr, conflict: conflictErr, status: http.StatusConflict},
	} {
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/metrics", nil)
		var conflicts []error
		if tt.conflict != nil {
			conflicts = append(conflicts, tt.conflict)
		}
		respondMetricsToggled(ctx, tt.enabled, tt.err, conflicts...)
		if rec.Code != tt.status {
			t.Fatalf("respondMetricsToggled = %d, want %d", rec.Code, tt.status)
		}
	}
}

func TestFaultGatewaysAndCertSource(t *testing.T) {
	g := &serviceGeneration{}
	g.availability.Store(&availableServices{})
	if caddySource, apisixSource := g.faultGateways(); caddySource != nil || apisixSource != nil {
		t.Fatal("empty availability produced sources")
	}
	g.availability.Store(&availableServices{apisixSvc: &apisix.Service{}, caddySvc: &caddy.Service{}})
	if caddySource, apisixSource := g.faultGateways(); caddySource == nil || apisixSource == nil {
		t.Fatal("available gateways were not adapted")
	}
}

func TestParseFileMode(t *testing.T) {
	for _, tt := range []struct {
		input string
		want  uint32
		ok    bool
	}{
		{"644", 0644, true},
		{"0755", 0755, true},
		{"000", 0, true},
		{"", 0, false},
		{"64", 0, false},
		{"888", 0, false},
		{"abc", 0, false},
	} {
		mode, err := parseFileMode(tt.input)
		if (err == nil) != tt.ok || (tt.ok && uint32(mode) != tt.want) {
			t.Fatalf("parseFileMode(%q) = %v, %v", tt.input, mode, err)
		}
	}
}
