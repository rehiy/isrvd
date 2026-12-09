package tunnel

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestNormalizeTarget(t *testing.T) {
	tests := []struct {
		name   string
		target string
		want   string
	}{
		{"default host", ":8080", "127.0.0.1:8080"},
		{"trim spaces", "  example.com:80  ", "example.com:80"},
		{"ipv4", "192.0.2.1:1", "192.0.2.1:1"},
		{"ipv6", "[::1]:443", "[::1]:443"},
		{"hostname with dash", "my-host.example.com:65535", "my-host.example.com:65535"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeTarget(tt.target)
			if err != nil {
				t.Fatalf("NormalizeTarget(%q) error: %v", tt.target, err)
			}
			if got != tt.want {
				t.Fatalf("NormalizeTarget(%q) = %q, want %q", tt.target, got, tt.want)
			}
		})
	}
}

func TestNormalizeTargetRejectsInvalid(t *testing.T) {
	tests := []struct {
		name   string
		target string
	}{
		{"missing port", "example.com"},
		{"missing colon", "127.0.0.1 8080"},
		{"ipv6 without brackets", "::1:443"},
		{"non numeric port", "127.0.0.1:http"},
		{"port zero", "127.0.0.1:0"},
		{"port too large", "127.0.0.1:65536"},
		{"negative port", "127.0.0.1:-1"},
		{"invalid host", "-bad:80"},
		{"host with slash", "example.com/x:80"},
		{"too long", strings.Repeat("a", 253) + ":80"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := NormalizeTarget(tt.target); err == nil {
				t.Fatalf("NormalizeTarget(%q) = %q, want error", tt.target, got)
			}
		})
	}
}

func TestPortMapHeaderRoundTrip(t *testing.T) {
	for _, tt := range []struct {
		proto string
		kind  byte
	}{
		{TCP, 1},
		{UDP, 2},
	} {
		t.Run(tt.proto, func(t *testing.T) {
			var buf bytes.Buffer
			if err := WritePortMapHeader(&buf, tt.proto, "127.0.0.1:8080"); err != nil {
				t.Fatalf("WritePortMapHeader: %v", err)
			}
			if buf.Bytes()[0] != PortMapMagic || buf.Bytes()[1] != tt.kind || buf.Bytes()[2] != byte(len("127.0.0.1:8080")) {
				t.Fatalf("unexpected header bytes: %v", buf.Bytes()[:3])
			}
			gotProto, gotTarget, err := ReadPortMapHeader(&buf)
			if err != nil {
				t.Fatalf("ReadPortMapHeader: %v", err)
			}
			if gotProto != tt.proto || gotTarget != "127.0.0.1:8080" || buf.Len() != 0 {
				t.Fatalf("round trip = %q, %q, remaining %d", gotProto, gotTarget, buf.Len())
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestWritePortMapHeaderErrors(t *testing.T) {
	if err := WritePortMapHeader(&bytes.Buffer{}, "unknown", "127.0.0.1:8080"); err == nil {
		t.Fatal("WritePortMapHeader accepted unknown protocol")
	}
	if err := WritePortMapHeader(&bytes.Buffer{}, TCP, strings.Repeat("a", 256)); err == nil {
		t.Fatal("WritePortMapHeader accepted oversize target")
	}
	if err := WritePortMapHeader(failingWriter{}, TCP, "127.0.0.1:8080"); err == nil {
		t.Fatal("WritePortMapHeader ignored write error")
	}
}

func TestReadPortMapHeaderErrors(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"short header", []byte{PortMapMagic, 1}},
		{"bad magic", []byte{'A', 1, 1, 'a'}},
		{"unknown protocol", []byte{PortMapMagic, 3, 1, 'a'}},
		{"short target", []byte{PortMapMagic, 1, 4, 'a'}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ReadPortMapHeader(bytes.NewReader(tt.data))
			if err == nil {
				t.Fatal("ReadPortMapHeader accepted invalid header")
			}
		})
	}
	if _, _, err := ReadPortMapHeader(bytes.NewReader([]byte{PortMapMagic, 1, 1, 'a'})); err != nil {
		t.Fatalf("valid header rejected: %v", err)
	}
}

func TestUDPFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	payload := []byte{0, 1, 2, 0xff}
	if err := WriteUDPFrame(&buf, payload); err != nil {
		t.Fatalf("WriteUDPFrame: %v", err)
	}
	if buf.Bytes()[0] != 0 || buf.Bytes()[1] != byte(len(payload)) {
		t.Fatalf("unexpected frame length prefix: %v", buf.Bytes()[:2])
	}
	got := make([]byte, 0xffff)
	n, err := ReadUDPFrame(&buf, got)
	if err != nil || n != len(payload) || !bytes.Equal(got[:n], payload) {
		t.Fatalf("round trip = %d, %q, %v", n, got[:n], err)
	}
}

func TestWriteUDPFrameDropsOversize(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteUDPFrame(&buf, make([]byte, 0x10000)); err != nil || buf.Len() != 0 {
		t.Fatalf("oversize frame = %d bytes, %v; want 0, nil", buf.Len(), err)
	}
}

func TestReadUDPFrameErrors(t *testing.T) {
	buf := make([]byte, 0xffff)
	if _, err := ReadUDPFrame(bytes.NewReader(nil), buf); !errors.Is(err, io.EOF) {
		t.Fatalf("empty frame error = %v, want io.EOF", err)
	}
	if _, err := ReadUDPFrame(bytes.NewReader([]byte{0}), buf); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("short prefix error = %v, want io.ErrUnexpectedEOF", err)
	}
	if _, err := ReadUDPFrame(bytes.NewReader([]byte{0, 4, 'a'}), buf); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("short payload error = %v, want io.ErrUnexpectedEOF", err)
	}
}
