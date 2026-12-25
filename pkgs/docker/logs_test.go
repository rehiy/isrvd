package docker

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/docker/docker/pkg/stdcopy"
	"github.com/rehiy/libgo/httpd"
)

func mixedLogFrames() string {
	return string(stdcopyFrame(byte(stdcopy.Stdout), "out\n")) + string(stdcopyFrame(byte(stdcopy.Stderr), "err\n"))
}

func TestLogSnapshotRead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reader io.Reader
		tty    bool
		limit  int64
		want   []string
	}{
		{"TTY", iotest.OneByteReader(strings.NewReader("first\nsecond\n")), true, maxLogSnapshotBytes, []string{"first\nsecond\n"}},
		{"multiplexed", strings.NewReader(mixedLogFrames()), false, maxLogSnapshotBytes, []string{"out\n", "err\n"}},
		{"exact limit", strings.NewReader("abcd"), true, 4, []string{"abcd"}},
		{"truncated TTY", strings.NewReader("abcdef"), true, 4, []string{"abcd", "\n[output truncated at 4 bytes]\n"}},
		{"truncated multiplexed", strings.NewReader(mixedLogFrames()), false, 5, []string{"out\n", "e", "\n[output truncated at 5 bytes]\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readLogSnapshot(tc.reader, tc.tty, tc.limit)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("snapshot = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	if _, err := readLogSnapshot(strings.NewReader(""), true, -1); err == nil {
		t.Fatal("negative limit accepted")
	}
	frames := mixedLogFrames()
	if logs, err := LogSnapshotRead(strings.NewReader(frames[:len(frames)-1]), false); logs != nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("incomplete frame snapshot = %q, %v; want unexpected EOF", logs, err)
	}
}

func TestLogOptions(t *testing.T) {
	if got := LogOptions("", false); got.Tail != "100" || got.Follow || !got.ShowStdout || !got.ShowStderr || !got.Timestamps {
		t.Fatalf("default options = %+v", got)
	}
	if got := LogOptions("50", true); got.Tail != "50" || !got.Follow {
		t.Fatalf("custom options = %+v", got)
	}
}

func TestLogStream(t *testing.T) {
	const (
		end          = "event: end\ndata: done\n\n"
		heartbeat    = "event: heartbeat\ndata: ping\n\n"
		unexpected   = "event: error\ndata: unexpected EOF\n\n"
		completeLine = "data: out\n\n"
	)
	outFrame := string(stdcopyFrame(byte(stdcopy.Stdout), "out\n"))
	errFrame := string(stdcopyFrame(byte(stdcopy.Stderr), "err\n"))
	readErr := errors.New("日志读取中断\r\nevent: end")
	for _, tc := range []struct {
		name, body string
		reader     io.Reader // nil 表示阻塞读，直到日志流关闭 reader。
		tty        bool
		cancelled  bool
		cancelAt   time.Duration
		err        error
	}{
		{name: "TTY", body: "data: first\ndata: second\n\n" + end, reader: strings.NewReader("first\nsecond\n"), tty: true},
		{name: "multiplexed", body: completeLine + "data: err\n\n" + end, reader: iotest.OneByteReader(strings.NewReader(outFrame + errFrame))},
		{name: "empty multiplexed", body: end, reader: strings.NewReader("")},
		{name: "short frame header", body: completeLine + unexpected, reader: strings.NewReader(outFrame + errFrame[:7]), err: io.ErrUnexpectedEOF},
		{name: "short frame payload", body: completeLine + unexpected, reader: strings.NewReader(outFrame + errFrame[:len(errFrame)-1]), err: io.ErrUnexpectedEOF},
		{name: "missing frame payload", body: completeLine + unexpected, reader: strings.NewReader(outFrame + errFrame[:8]), err: io.ErrUnexpectedEOF},
		{name: "empty TTY", body: end, reader: strings.NewReader(""), tty: true},
		{name: "read error", body: "data: before error\n\nevent: error\ndata: 日志读取中断\\r\\nevent: end\n\n",
			reader: io.MultiReader(strings.NewReader("before error\n"), iotest.ErrReader(readErr)), tty: true, err: readErr},
		{name: "already cancelled", reader: strings.NewReader("no output"), tty: true, cancelled: true},
		{name: "before heartbeat", cancelled: true, cancelAt: 25*time.Second - time.Nanosecond},
		{name: "heartbeat", body: heartbeat, cancelled: true, cancelAt: 25*time.Second + time.Nanosecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tc.cancelled {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.cancelAt)
					defer cancel()
				}
				reader := &trackedLogReader{}
				if tc.reader == nil {
					r, writer := io.Pipe()
					defer writer.Close()
					reader.ReadCloser = r
				} else {
					reader.ReadCloser = io.NopCloser(tc.reader)
				}
				resp := httptest.NewRecorder()
				w, err := httpd.NewEventWriter(resp)
				if err != nil {
					t.Fatal(err)
				}
				if err := LogStream(ctx, w, reader, tc.tty, "container-id"); err != tc.err {
					t.Fatalf("LogStream() = %v; want %v", err, tc.err)
				}
				if !reader.closed {
					t.Error("LogStream did not close the reader")
				}
				if got := resp.Body.String(); got != tc.body {
					t.Fatalf("SSE body = %q, want %q", got, tc.body)
				}
			})
		})
	}
}

func TestLogStreamCancelWaitsForWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w := &blockingLogWriter{release: make(chan struct{})}
		reader := &trackedLogReader{ReadCloser: io.NopCloser(strings.NewReader("in flight"))}
		done := make(chan struct{})
		go func() {
			defer close(done)
			if err := LogStream(ctx, w, reader, true, "container-id"); err != nil {
				t.Errorf("LogStream() after cancellation = %v", err)
			}
		}()
		synctest.Wait() // 确认 goroutine 已阻塞在响应写入中。
		if !w.started {
			t.Error("log write did not start")
		}
		cancel()
		synctest.Wait()
		if !reader.closed {
			t.Error("reader still open while cancellation waits for the write")
		}
		select {
		case <-done:
			t.Error("LogStream returned before the in-flight write finished")
		default:
		}
		close(w.release)
		<-done
		if w.event != "" {
			t.Errorf("cancelled stream sent event %q", w.event)
		}
	})
}

type trackedLogReader struct {
	io.ReadCloser
	closed bool
}

func (r *trackedLogReader) Close() error {
	r.closed = true
	return r.ReadCloser.Close()
}

type blockingLogWriter struct {
	eventCapture
	release chan struct{}
	started bool
}

func (w *blockingLogWriter) Write(p []byte) (int, error) {
	w.started = true
	<-w.release
	return len(p), nil
}
