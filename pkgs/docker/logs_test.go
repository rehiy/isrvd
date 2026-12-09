package docker

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/docker/docker/pkg/stdcopy"
)

func TestLogSnapshotReadTTY(t *testing.T) {
	got, err := LogSnapshotRead(strings.NewReader("first\nsecond\n"), true)
	if err != nil {
		t.Fatalf("LogSnapshotRead: %v", err)
	}
	if len(got) != 1 || got[0] != "first\nsecond\n" {
		t.Fatalf("tty snapshot = %q, want joined output", got)
	}
}

func TestLogSnapshotReadMultiplexed(t *testing.T) {
	var buf bytes.Buffer
	stdout := stdcopy.NewStdWriter(&buf, stdcopy.Stdout)
	stderr := stdcopy.NewStdWriter(&buf, stdcopy.Stderr)
	if _, err := stdout.Write([]byte("out\n")); err != nil {
		t.Fatalf("write stdout frame: %v", err)
	}
	if _, err := stderr.Write([]byte("err\n")); err != nil {
		t.Fatalf("write stderr frame: %v", err)
	}
	got, err := LogSnapshotRead(&buf, false)
	if err != nil {
		t.Fatalf("LogSnapshotRead: %v", err)
	}
	if len(got) != 2 || got[0] != "out\n" || got[1] != "err\n" {
		t.Fatalf("multiplexed snapshot = %q", got)
	}
}

func TestReadLogSnapshotTruncation(t *testing.T) {
	got, err := readLogSnapshot(strings.NewReader("abcdef"), true, 4)
	if err != nil {
		t.Fatalf("readLogSnapshot: %v", err)
	}
	if len(got) != 2 || got[0] != "abcd" || got[1] != "\n[output truncated at 4 bytes]\n" {
		t.Fatalf("truncated snapshot = %q", got)
	}
	if _, err := readLogSnapshot(strings.NewReader(""), true, -1); err == nil {
		t.Fatal("negative limit accepted")
	}
}

func TestLogOptions(t *testing.T) {
	got := LogOptions("", false)
	if got.Tail != "100" || got.Follow || !got.ShowStdout || !got.ShowStderr || !got.Timestamps {
		t.Fatalf("default options = %+v", got)
	}
	got = LogOptions("50", true)
	if got.Tail != "50" || !got.Follow {
		t.Fatalf("custom options = %+v", got)
	}
}

func TestLogErrorWrite(t *testing.T) {
	var buf bytes.Buffer
	LogErrorWrite(&buf, "读取失败")
	if buf.String() != "[读取失败]\n" {
		t.Fatalf("LogErrorWrite() = %q", buf.String())
	}
}

func TestLogStreamCancel(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cancelled, err := LogStream(ctx, io.Discard, reader, true, "container-id")
	if err != nil || !cancelled {
		t.Fatalf("LogStream() = %v, %v; want cancelled with no error", cancelled, err)
	}
}
