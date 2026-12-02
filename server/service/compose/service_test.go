package compose

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedeployRequiresMatchingName(t *testing.T) {
	current := "name: example\nservices:\n  app:\n    image: alpine\n"
	cases := []struct {
		name, content string
		ok            bool
	}{
		{"missing", "services:\n  app:\n    image: alpine\n", false},
		{"empty", "name: ''\nservices:\n  app:\n    image: alpine\n", false},
		{"renamed", "name: other\nservices:\n  app:\n    image: alpine\n", false},
		{"matching", current, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := new(Service).resolveRedeployContent(t.Context(), "example", t.TempDir(), current, RedeployRequest{Content: &tc.content})
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want success %v", err, tc.ok)
			}
		})
	}
}

type attachmentHTTPFunc func(*http.Request) (*http.Response, error)

func (f attachmentHTTPFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

type attachmentBody struct {
	io.Reader
	closed bool
}

func (b *attachmentBody) Close() error {
	b.closed = true
	return nil
}

func TestPrepareAttachments(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	file, err := writer.Create("data/example.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, "example"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	const address = "https://archive.example.test/example.zip"
	for _, tc := range []struct {
		name          string
		req           DeployRequest
		status, calls int
		wantError     string
	}{
		{name: "no attachment"},
		{name: "upload takes precedence", req: DeployRequest{InitFile: bytes.NewReader(archive.Bytes()), InitURL: address}},
		{name: "download", req: DeployRequest{InitURL: address}, status: http.StatusOK, calls: 1},
		{name: "download status", req: DeployRequest{InitURL: address}, status: http.StatusNotFound, calls: 1, wantError: "HTTP 404"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			body := &attachmentBody{Reader: bytes.NewReader(archive.Bytes())}
			svc := &Service{attachmentHTTP: attachmentHTTPFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodGet || req.URL.String() != address {
					t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
				}
				if deadline, ok := req.Context().Deadline(); !ok || time.Until(deadline) > 5*time.Minute {
					t.Fatal("attachment request must have a bounded deadline")
				}
				return &http.Response{StatusCode: tc.status, Body: body}, nil
			})}
			dir := t.TempDir()
			rollback, err := svc.prepareAttachments(t.Context(), dir, tc.req)
			if calls != tc.calls || body.closed != (tc.calls != 0) {
				t.Fatalf("client calls = %d, response body closed = %v", calls, body.closed)
			}
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || rollback != nil {
					t.Fatalf("expected %s without extraction, got %v", tc.wantError, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.req.InitFile == nil && tc.req.InitURL == "" {
				if rollback != nil {
					t.Fatal("no attachment should require cleanup")
				}
				return
			}
			path := filepath.Join(dir, "data", "example.txt")
			if data, err := os.ReadFile(path); err != nil || string(data) != "example" {
				t.Fatalf("extracted attachment = %q (%v)", data, err)
			}
			if rollback == nil {
				t.Fatal("missing attachment rollback")
			}
			if err := rollback(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("rollback did not remove attachment: %v", err)
			}
		})
	}
	if _, err := new(Service).prepareAttachments(t.Context(), t.TempDir(), DeployRequest{InitURL: address}); err == nil {
		t.Fatal("absent client must not fall back to a global client")
	}
}
