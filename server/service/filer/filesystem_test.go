package filer

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"isrvd/pkgs/helper"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestFileListSortingAndLinkInfo(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "b.txt"), "bb")
	writeTestFile(t, filepath.Join(dir, "a.txt"), "a")
	if err := os.Mkdir(filepath.Join(dir, "z-dir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("z-dir", filepath.Join(dir, "link-dir")); err != nil {
		t.Fatal(err)
	}
	s := NewService()
	list, err := s.FileList(dir, "")
	if err != nil || len(list) != 4 {
		t.Fatalf("FileList = %+v, %v", list, err)
	}
	if list[0].Name != "link-dir" || !list[0].IsDir || !list[0].IsLink || list[0].LinkTarget != "z-dir" {
		t.Fatalf("directory link = %+v", list[0])
	}
	if list[1].Name != "z-dir" || !list[1].IsDir || list[1].IsLink {
		t.Fatalf("directory = %+v", list[1])
	}
	if list[2].Name != "a.txt" || list[2].Size != 1 || list[2].Mode == "" || list[2].ModeO == "" || list[2].ModTime.IsZero() {
		t.Fatalf("sorted file = %+v", list[2])
	}
	if list[3].Name != "b.txt" || list[3].Path != "b.txt" {
		t.Fatalf("last file = %+v", list[3])
	}
	withRel, err := s.FileList(dir, "current/dir")
	if err != nil || withRel[0].Path != "current/dir/link-dir" {
		t.Fatalf("relative path = %+v, %v", withRel, err)
	}
	if _, err := s.FileList(filepath.Join(dir, "missing"), ""); err == nil {
		t.Fatal("missing directory accepted")
	}
	if isLink, target := resolveLinkInfo(filepath.Join(dir, "a.txt")); isLink || target != "" {
		t.Fatalf("regular file link info = %v, %q", isLink, target)
	}
	if isLink, _ := resolveLinkInfo(filepath.Join(dir, "missing")); isLink {
		t.Fatal("missing path reported as a link")
	}
}

func TestFileOpenAndReadBoundaries(t *testing.T) {
	dir := t.TempDir()
	s := NewService()
	file := filepath.Join(dir, "text.txt")
	writeTestFile(t, file, "hello")
	f, info, err := s.FileOpen(file)
	if err != nil || info == nil || info.Size() != 5 {
		t.Fatalf("FileOpen = %+v, %v", info, err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.FileOpen(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, _, err := s.FileOpen(dir); err == nil || err.Error() != "路径是目录" {
		t.Fatalf("directory open = %v", err)
	}
	if data, err := s.FileRead(file); err != nil || string(data) != "hello" {
		t.Fatalf("FileRead = %q, %v", data, err)
	}
	if _, err := s.FileRead(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing read accepted")
	}
	writeTestFile(t, filepath.Join(dir, "binary"), string([]byte{0, 1, 2}))
	if _, err := s.FileRead(filepath.Join(dir, "binary")); !errors.Is(err, helper.ErrBinary) {
		t.Fatalf("binary read = %v", err)
	}
	large := filepath.Join(dir, "large.txt")
	f, err = os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(helper.MaxEditableFileBytes + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := s.FileRead(large); !errors.Is(err, helper.ErrTooLarge) {
		t.Fatalf("oversized read = %v", err)
	}
}

func TestFileWriteCreateAndCreateOnly(t *testing.T) {
	dir := t.TempDir()
	s := NewService()
	ctx := context.Background()
	nested := filepath.Join(dir, "nested", "deep", "item.txt")
	if err := s.FileCreate(ctx, nested, []byte("created")); err != nil {
		t.Fatalf("FileCreate: %v", err)
	}
	if data, err := os.ReadFile(nested); err != nil || string(data) != "created" {
		t.Fatalf("created file = %q, %v", data, err)
	}
	if err := s.FileWrite(ctx, nested, []byte("updated")); err != nil {
		t.Fatalf("FileWrite: %v", err)
	}
	if data, err := os.ReadFile(nested); err != nil || string(data) != "updated" {
		t.Fatalf("overwritten file = %q, %v", data, err)
	}
	if err := s.FileWriteFrom(ctx, nested, bytes.NewReader([]byte("stream"))); err != nil {
		t.Fatalf("FileWriteFrom: %v", err)
	}
	if data, err := os.ReadFile(nested); err != nil || string(data) != "stream" {
		t.Fatalf("streamed file = %q, %v", data, err)
	}
	only := filepath.Join(dir, "only", "new.txt")
	if err := s.FileCreateOnly(ctx, only, []byte("exclusive")); err != nil {
		t.Fatalf("FileCreateOnly: %v", err)
	}
	if err := s.FileCreateOnly(ctx, only, []byte("again")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("conflicting create-only = %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.FileCreateOnly(cancelled, filepath.Join(dir, "only", "cancel.txt"), []byte("x")); err == nil {
		t.Fatal("canceled creation succeeded")
	}
	if err := s.FileCreate(ctx, filepath.Join(nested, "child"), []byte("x")); err == nil {
		t.Fatal("creating a file under a regular file succeeded")
	}
	if err := s.FileCreateOnly(ctx, filepath.Join(nested, "child"), []byte("x")); err == nil {
		t.Fatal("creating under a regular file succeeded")
	}
	if err := s.FileMkdir(filepath.Join(dir, "newdir")); err != nil {
		t.Fatalf("FileMkdir: %v", err)
	}
	if err := s.FileMkdir(filepath.Join(dir, "newdir")); err == nil {
		t.Fatal("duplicate mkdir succeeded")
	}
	if err := s.FileWriteFrom(ctx, filepath.Join(dir, "missing-root", "x"), strings.NewReader("x")); err == nil {
		t.Fatal("write into a missing directory succeeded")
	}
	if err := os.Symlink(nested, filepath.Join(dir, "alias.txt")); err != nil {
		t.Fatal(err)
	}
	if err := s.FileWrite(ctx, filepath.Join(dir, "alias.txt"), []byte("via-link")); err != nil {
		t.Fatalf("write through symlink: %v", err)
	}
	if data, err := os.ReadFile(nested); err != nil || string(data) != "via-link" {
		t.Fatalf("symlink target = %q, %v", data, err)
	}
}

func TestFileChmodDirSizeAndPreviewTypes(t *testing.T) {
	dir := t.TempDir()
	s := NewService()
	file := filepath.Join(dir, "item.txt")
	writeTestFile(t, file, "12345")
	if err := s.FileChmod(file, "0640"); err != nil {
		t.Fatalf("FileChmod: %v", err)
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("mode = %v, %v", info.Mode().Perm(), err)
	}
	if err := s.FileChmod(file, "not-octal"); err == nil || !strings.Contains(err.Error(), "无效的权限值") {
		t.Fatalf("invalid mode = %v", err)
	}
	if err := s.FileChmod(filepath.Join(dir, "missing"), "0644"); err == nil {
		t.Fatal("chmod on missing path succeeded")
	}
	writeTestFile(t, filepath.Join(dir, "sub", "nested.txt"), "1234567890")
	size, err := s.DirSize(context.Background(), dir)
	if err != nil || size != 15 {
		t.Fatalf("DirSize = %d, %v", size, err)
	}
	if size, err := s.DirSize(context.Background(), filepath.Join(dir, "sub")); err != nil || size != 10 {
		t.Fatalf("DirSize(sub) = %d, %v", size, err)
	}
	if _, err := s.DirSize(context.Background(), filepath.Join(dir, "missing")); err == nil {
		t.Fatal("DirSize on missing path succeeded")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.DirSize(cancelled, dir); err == nil {
		t.Fatal("DirSize with canceled context succeeded")
	}
	for _, tt := range []struct {
		ext, want string
	}{
		{".PNG", "image/png"},
		{".pdf", "application/pdf"},
		{".txt", ""},
		{"", ""},
	} {
		if got := s.PreviewContentType(tt.ext); got != tt.want {
			t.Fatalf("PreviewContentType(%q) = %q, want %q", tt.ext, got, tt.want)
		}
	}
}

func makeZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestFileUnzipTargets(t *testing.T) {
	dir := t.TempDir()
	s := NewService()
	archive := filepath.Join(dir, "bundle.zip")
	makeZip(t, archive, map[string]string{"one.txt": "one", "sub/two.txt": "two"})
	if err := s.FileUnzip(context.Background(), archive, ""); err != nil {
		t.Fatalf("default target: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "sub", "two.txt")); err != nil || string(data) != "two" {
		t.Fatalf("extracted content = %q, %v", data, err)
	}
	explicit := filepath.Join(dir, "dest")
	if err := s.FileUnzip(context.Background(), archive, explicit); err != nil {
		t.Fatalf("explicit target: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(explicit, "one.txt")); err != nil || string(data) != "one" {
		t.Fatalf("explicit extraction = %q, %v", data, err)
	}
	writeTestFile(t, filepath.Join(dir, "invalid.zip"), "not-a-zip")
	if err := s.FileUnzip(context.Background(), filepath.Join(dir, "invalid.zip"), ""); err == nil {
		t.Fatal("invalid archive accepted")
	}
	if err := s.FileUnzip(context.Background(), archive, filepath.Join(archive, "child")); err == nil {
		t.Fatal("unzip into a file path succeeded")
	}
}
