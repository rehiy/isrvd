package prometheus

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchSafety(t *testing.T) {
	var redirected bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-KEY") != "" || r.Header.Get("Accept") != "text/plain;version=0.0.4" {
			t.Error("unexpected management credential or content negotiation")
		}
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/destination", http.StatusFound)
		case "/destination":
			redirected = true
		case "/large":
			_, _ = io.Copy(w, strings.NewReader(strings.Repeat("x", MaxPrometheusBodyBytes+1)))
		default:
			_, _ = io.WriteString(w, "example_metric 1\n")
		}
	}))
	defer server.Close()
	data, err := FetchPrometheus(context.Background(), server.URL+"/metrics")
	if err != nil || string(data) != "example_metric 1\n" {
		t.Fatalf("raw exposition changed: %s %v", data, err)
	}
	if _, err := FetchPrometheus(context.Background(), server.URL+"/redirect"); err == nil || redirected {
		t.Fatal("redirect followed or accepted")
	}
	if _, err := FetchPrometheus(context.Background(), server.URL+"/large"); err == nil {
		t.Fatal("unbounded response accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := FetchPrometheus(ctx, server.URL+"/?token=private-value"); err == nil || !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "private-value") {
		t.Fatal("cancellation lost or URL credential exposed")
	}
	if _, err := FetchPrometheus(context.Background(), "file:///etc/passwd"); err == nil {
		t.Fatal("non-HTTP endpoint accepted")
	}
}
