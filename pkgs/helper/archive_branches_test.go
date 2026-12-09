package helper

import (
	"archive/zip"
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type zipBranchEntry struct {
	name    string
	mode    fs.FileMode
	content string
}

func writeZIPBranches(t *testing.T, entries []zipBranchEntry) string {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.mode != 0 {
			header.SetMode(entry.mode)
		} else {
			header.SetMode(0644)
		}
		w, err := z.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "data.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractZIPEntryBranches(t *testing.T) {
	for _, tt := range []struct {
		name    string
		entries []zipBranchEntry
		setup   func(string) func()
		cancel  bool
		limit   uint64
		want    string
	}{
		{name: "invalid path", entries: []zipBranchEntry{{name: "../escape.txt", content: "x"}}, want: "非法 ZIP 路径"},
		{name: "unsupported type", entries: []zipBranchEntry{{name: "link", mode: os.ModeSymlink | 0777, content: "target"}}, want: "不支持的 ZIP 文件类型"},
		{name: "declared size limit", entries: []zipBranchEntry{{name: "big.txt", content: strings.Repeat("x", 200)}}, limit: 10, want: "超过限制"},
		{name: "directory conflict", entries: []zipBranchEntry{{name: "conflict/inner.txt", content: "x"}}, setup: func(dir string) func() {
			if err := os.WriteFile(filepath.Join(dir, "conflict"), []byte("file"), 0600); err != nil {
				t.Fatal(err)
			}
			return func() {}
		}, want: ""},
		{name: "same file as archive", entries: []zipBranchEntry{{name: "same.txt", content: "x"}}, setup: func(dir string) func() {
			return func() {}
		}, want: "同名"},
		{name: "existing target", entries: []zipBranchEntry{{name: "exists.txt", content: "x"}}, setup: func(dir string) func() {
			if err := os.WriteFile(filepath.Join(dir, "exists.txt"), []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			return func() {}
		}, want: ""},
		{name: "canceled context", entries: []zipBranchEntry{{name: "a.txt", content: "x"}}, cancel: true, want: "context canceled"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeZIPBranches(t, tt.entries)
			dir := t.TempDir()
			if tt.name == "same file as archive" {
				if err := os.Link(path, filepath.Join(dir, "same.txt")); err != nil {
					t.Fatal(err)
				}
			}
			if tt.setup != nil {
				tt.setup(dir)
			}
			ctx := context.Background()
			if tt.cancel {
				canceled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = canceled
			}
			cleanup, err := ExtractZIP(ctx, path, dir, false, tt.limit)
			if tt.want == "" {
				if err == nil {
					t.Fatal("expected extraction failure")
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
			if cleanup != nil {
				_ = cleanup()
			}
		})
	}
}

func TestExtractZIPDirectoriesAndRollback(t *testing.T) {
	path := writeZIPBranches(t, []zipBranchEntry{
		{name: "./", mode: fs.ModeDir | 0755},
		{name: "d/", mode: fs.ModeDir | 0755},
		{name: "d/", mode: fs.ModeDir | 0755},
		{name: "d/f.txt", content: "hello"},
	})
	dir := t.TempDir()
	cleanup, err := ExtractZIP(context.Background(), path, dir, false, 0)
	if err != nil || cleanup == nil {
		t.Fatalf("extract = %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "d", "f.txt")); err != nil || string(data) != "hello" {
		t.Fatalf("extracted content = %q (%v)", data, err)
	}
	// A directory with an extra file cannot be removed by the rollback function.
	if err := os.WriteFile(filepath.Join(dir, "d", "extra.txt"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err == nil {
		t.Fatal("rollback should report the non-empty directory removal failure")
	}

	// Overwrite mode returns a no-op rollback.
	cleanup, err = ExtractZIP(context.Background(), path, t.TempDir(), true, 0)
	if err != nil || cleanup == nil {
		t.Fatalf("overwrite extract = %v", err)
	}
	if err := cleanup(); err != nil {
		t.Fatalf("overwrite rollback = %v", err)
	}

	// A canceled context still returns a usable rollback function.
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	cleanup, err = ExtractZIP(canceled, path, t.TempDir(), false, 0)
	if err == nil || cleanup == nil {
		t.Fatalf("canceled extract = %v", err)
	}
	if err := cleanup(); err != nil {
		t.Fatalf("empty rollback = %v", err)
	}
	// Removing the destination before rollback reports the root open failure.
	missing := t.TempDir()
	createdPath := writeZIPBranches(t, []zipBranchEntry{{name: "nested/f.txt", content: "x"}})
	cleanup, err = ExtractZIP(context.Background(), createdPath, missing, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(missing); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(); err == nil {
		t.Fatal("rollback should report the missing root")
	}
}

func TestZIPCreateBranches(t *testing.T) {
	if err := ZIPCreate(context.Background(), filepath.Join(t.TempDir(), "missing", "source")); err == nil {
		t.Fatal("ZIPCreate with a missing parent should fail")
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := RootZIPCreate(context.Background(), root, "missing/source"); err == nil {
		t.Fatal("RootZIPCreate with a missing parent should fail")
	}
	if err := RootZIPCreate(context.Background(), root, "missing"); err == nil {
		t.Fatal("RootZIPCreate with a missing source should fail")
	}
	if err := root.Mkdir("parent", 0755); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("parent/source", []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RootZIPCreate(context.Background(), root, "parent/source"); err != nil {
		t.Fatalf("nested source = %v", err)
	}
	if _, err := root.Stat("parent/source.zip"); err != nil {
		t.Fatalf("archive not created: %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RootZIPCreate(canceled, root, "parent/source"); err == nil {
		t.Fatal("canceled compression should fail")
	}
	if runtime.GOOS != "windows" {
		if err := root.Symlink("parent/source", "link"); err == nil {
			if err := RootZIPCreate(context.Background(), root, "link"); err == nil || !strings.Contains(err.Error(), "不支持的 ZIP 文件类型") {
				t.Fatalf("symlink source = %v", err)
			}
		}
	}
}
