package shell

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestParseTerminalResize(t *testing.T) {
	tests := []struct {
		name     string
		data     string
		wantCols int
		wantRows int
		wantOK   bool
	}{
		{"valid", ResizeControlPrefix + "120:40", 120, 40, true},
		{"minimum", ResizeControlPrefix + "10:3", 10, 3, true},
		{"maximum", ResizeControlPrefix + "1000:1000", 1000, 1000, true},
		{"not a control frame", "hello", 0, 0, false},
		{"missing separator", ResizeControlPrefix + "120", 0, 0, true},
		{"non numeric cols", ResizeControlPrefix + "abc:40", 0, 0, true},
		{"non numeric rows", ResizeControlPrefix + "120:abc", 0, 0, true},
		{"cols too small", ResizeControlPrefix + "9:40", 0, 0, true},
		{"rows too small", ResizeControlPrefix + "120:2", 0, 0, true},
		{"cols too large", ResizeControlPrefix + "1001:40", 0, 0, true},
		{"rows too large", ResizeControlPrefix + "120:1001", 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cols, rows, ok := parseTerminalResize([]byte(tt.data))
			if cols != tt.wantCols || rows != tt.wantRows || ok != tt.wantOK {
				t.Fatalf("parseTerminalResize(%q) = %d, %d, %v; want %d, %d, %v", tt.data, cols, rows, ok, tt.wantCols, tt.wantRows, tt.wantOK)
			}
		})
	}
}

type chunkReader struct {
	chunks [][]byte
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[0])
	r.chunks[0] = r.chunks[0][n:]
	if len(r.chunks[0]) == 0 {
		r.chunks = r.chunks[1:]
	}
	return n, nil
}

func TestTerminalResizeReader(t *testing.T) {
	var resized [][2]int
	r := terminalResizeReader{
		reader: &chunkReader{chunks: [][]byte{[]byte(ResizeControlPrefix + "100:30"), []byte("hello")}},
		resize: func(cols, rows int) { resized = append(resized, [2]int{cols, rows}) },
	}
	buf := make([]byte, 64)
	var out strings.Builder
	for {
		n, err := r.Read(buf)
		out.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
	}
	if out.String() != "hello" {
		t.Fatalf("reader output = %q, want %q", out.String(), "hello")
	}
	if len(resized) != 1 || resized[0] != [2]int{100, 30} {
		t.Fatalf("resize calls = %v, want [[100 30]]", resized)
	}
}

func TestTerminalResizeReaderInvalidFrame(t *testing.T) {
	var resized [][2]int
	r := terminalResizeReader{
		reader: &chunkReader{chunks: [][]byte{[]byte(ResizeControlPrefix + "invalid"), []byte("data")}},
		resize: func(cols, rows int) { resized = append(resized, [2]int{cols, rows}) },
	}
	buf := make([]byte, 64)
	var out strings.Builder
	for {
		n, err := r.Read(buf)
		out.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
	}
	if out.String() != "data" || len(resized) != 1 || resized[0] != [2]int{0, 0} {
		t.Fatalf("output = %q, resize calls = %v", out.String(), resized)
	}
}

func TestChunkReaderLongChunk(t *testing.T) {
	r := &chunkReader{chunks: [][]byte{[]byte("abcdef")}}
	buf := make([]byte, 2)
	var out strings.Builder
	for {
		n, err := r.Read(buf)
		out.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
	}
	if out.String() != "abcdef" {
		t.Fatalf("chunkReader output = %q", out.String())
	}
}

type closerStub struct {
	calls int
	err   error
}

func (c *closerStub) Close() error {
	c.calls++
	return c.err
}

func (c *closerStub) Write(p []byte) (int, error) {
	return len(p), nil
}

func (c *closerStub) Read([]byte) (int, error) {
	return 0, io.EOF
}

func TestMultiCloser(t *testing.T) {
	wantErr := errors.New("close failed")
	first := &closerStub{err: wantErr}
	second := &closerStub{}
	closers := multiCloser{nil, first, second}
	if err := closers.Close(); !errors.Is(err, wantErr) {
		t.Fatalf("Close() = %v, want %v", err, wantErr)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("close calls = %d, %d; want 1, 1", first.calls, second.calls)
	}
}

func TestTerminalCloser(t *testing.T) {
	stdin := &closerStub{}
	stdout := &closerStub{}
	if err := terminalCloser(stdin, stdout, nil).Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if stdin.calls != 1 || stdout.calls != 1 {
		t.Fatalf("fallback close calls = %d, %d; want 1, 1", stdin.calls, stdout.calls)
	}
	called := false
	if err := terminalCloser(stdin, stdout, func() { called = true }).Close(); err != nil || !called {
		t.Fatalf("custom close callback called = %v, error %v", called, err)
	}
	if stdin.calls != 1 || stdout.calls != 1 {
		t.Fatalf("custom close touched streams: %d, %d", stdin.calls, stdout.calls)
	}
	if closerFrom("not a closer") != nil {
		t.Fatal("closerFrom accepted a value without Close")
	}
}
