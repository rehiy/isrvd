package helper

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRemoteHost(t *testing.T) {
	for _, tt := range []struct {
		remote, want string
	}{
		{"127.0.0.1:8080", "127.0.0.1"},
		{"[::1]:443", "::1"},
		{"198.51.100.10:1234", "198.51.100.10"},
		{"no-port", "no-port"},
		{"", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tt.remote
		if got := RemoteHost(r); got != tt.want {
			t.Fatalf("RemoteHost(%q) = %q, want %q", tt.remote, got, tt.want)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := RemoteHost(r); got != "127.0.0.1" {
		t.Fatalf("forwarded header must be ignored, got %q", got)
	}
}

func TestIsWebSocket(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  bool
	}{
		{"websocket", true}, {"WebSocket", true}, {"WEBSOCKET", true},
		{"h2c", false}, {"", false}, {"websocket, h2c", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Upgrade", tt.value)
		if got := IsWebSocket(r); got != tt.want {
			t.Fatalf("IsWebSocket(%q) = %v, want %v", tt.value, got, tt.want)
		}
	}
}

func TestMuxPattern(t *testing.T) {
	for _, tt := range []struct {
		method, path, want string
	}{
		{"GET", "/api/docker/containers/:id", "GET /api/docker/containers/{id}"},
		{"POST", "/api/files/*path", "POST /api/files/{path...}"},
		{"", "/api/overview", "/api/overview"},
		{"ANY", "/api/:name/*rest", "/api/{name}/{rest...}"},
		{"PUT", "/plain/path", "PUT /plain/path"},
	} {
		if got := MuxPattern(tt.method, tt.path); got != tt.want {
			t.Fatalf("MuxPattern(%q, %q) = %q, want %q", tt.method, tt.path, got, tt.want)
		}
	}
}

func TestSecretBox(t *testing.T) {
	aead, err := NewSecretAEAD("isrvd-webssh", "material-1")
	if err != nil || aead == nil {
		t.Fatalf("NewSecretAEAD = %v (%v)", aead, err)
	}
	sealed, err := SealSecret(aead, "s3cret 中文")
	if err != nil || !strings.HasPrefix(sealed, SecretPrefix) || strings.Contains(sealed, "s3cret") {
		t.Fatalf("SealSecret = %q (%v)", sealed, err)
	}
	again, err := SealSecret(aead, "s3cret 中文")
	if err != nil || again == sealed {
		t.Fatalf("nonce reuse: %q / %q (%v)", sealed, again, err)
	}
	plain, err := OpenSecret(aead, sealed)
	if err != nil || plain != "s3cret 中文" {
		t.Fatalf("OpenSecret = %q (%v)", plain, err)
	}
	if got, err := OpenSecret(aead, "legacy-plain"); !errors.Is(err, ErrSecretNotSealed) || got != "" {
		t.Fatalf("plain value = %q (%v)", got, err)
	}
	if got, err := OpenSecret(aead, SecretPrefix+"!!!not-base64"); !errors.Is(err, ErrSecretNotSealed) || got != "" {
		t.Fatalf("corrupted base64 = %q (%v)", got, err)
	}
	if got, err := OpenSecret(aead, SecretPrefix+"AQID"); err == nil || got != "" {
		t.Fatalf("too-short ciphertext = %q (%v)", got, err)
	}
	other, err := NewSecretAEAD("isrvd-webssh", "material-2")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := OpenSecret(other, sealed); err == nil || got != "" {
		t.Fatalf("wrong material = %q (%v)", got, err)
	}
	labeled, err := NewSecretAEAD("another-label", "material-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSecret(labeled, sealed); err == nil {
		t.Fatal("different label decrypted the value")
	}
}

func TestEditBufferWriteAndExceeded(t *testing.T) {
	var buf EditBuffer
	n, err := buf.Write([]byte("hello"))
	if err != nil || n != 5 || buf.String() != "hello" || buf.Exceeded() {
		t.Fatalf("first write = %d / %q / %v", n, buf.String(), err)
	}
	large := bytes.Repeat([]byte("x"), 1024)
	for range 8 {
		if _, err := buf.Write(large); err != nil {
			t.Fatal(err)
		}
	}
	if buf.Exceeded() {
		t.Fatal("small writes should not exceed the limit")
	}
	// 恰好写到上限+1 字节时触发 ErrTooLarge，且缓冲保留上限+1 的哨兵字节。
	remaining := MaxEditableFileBytes + 1 - int64(buf.Len())
	n, err = buf.Write(bytes.Repeat([]byte("y"), int(remaining)+10))
	if !errors.Is(err, ErrTooLarge) || int64(n) != remaining || !buf.Exceeded() {
		t.Fatalf("overflow write = %d / %v / exceeded=%v", n, err, buf.Exceeded())
	}
	if n, err := buf.Write([]byte("z")); !errors.Is(err, ErrTooLarge) || n != 0 {
		t.Fatalf("write after overflow = %d / %v", n, err)
	}
	if !utf8.Valid(buf.Bytes()) {
		t.Fatal("buffer should remain valid UTF-8")
	}
}
