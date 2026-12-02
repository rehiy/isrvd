package filer

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"isrvd/pkgs/helper"
	"isrvd/server/config"
)

func TestScopedFileMutations(t *testing.T) {
	home := t.TempDir()
	previous := config.Current()
	snapshot := *previous
	snapshot.Members = map[string]*config.MemberConfig{"member": {HomeDirectory: home}}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	s := NewService()
	if err := s.FileDelete("", "item"); !errors.Is(err, ErrPathOutsideHome) {
		t.Errorf("delete without a member: %v", err)
	}
	if err := s.FileRename("unknown", "item", "other"); !errors.Is(err, ErrPathOutsideHome) {
		t.Errorf("rename without a member: %v", err)
	}
	if err := s.FileZip(t.Context(), "unknown", "item"); !errors.Is(err, ErrPathOutsideHome) {
		t.Errorf("zip without a member: %v", err)
	}
	for _, path := range []string{".", "/", "nested/.."} {
		if err := s.FileDelete("member", path); !errors.Is(err, ErrHomeArchive) {
			t.Errorf("delete root %q: %v", path, err)
		}
		if err := s.FileZip(t.Context(), "member", path); !errors.Is(err, ErrHomeArchive) {
			t.Errorf("zip root %q: %v", path, err)
		}
		if err := s.FileRename("member", path, "other"); !errors.Is(err, ErrHomeRename) {
			t.Errorf("rename root %q: %v", path, err)
		}
	}
	if err := os.Mkdir(filepath.Join(home, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "nested", "item"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.FileRename("member", "nested/item", ".."); !errors.Is(err, ErrHomeRename) {
		t.Fatalf("rename to root: %v", err)
	}
	if err := s.FileRename("member", "nested/item", "new/item"); err != nil {
		t.Fatal(err)
	}
	if err := s.FileZip(t.Context(), "member", "nested/new"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "nested", "new.zip")); err != nil {
		t.Fatal(err)
	}
	if err := s.FileDelete("member", "nested/new"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "nested", "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source still present: %v", err)
	}
}

func TestScopedMutationsRejectOutOfHomePath(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, "external")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, path := range []string{"external", "external/missing/item"} {
		if _, err := scopedPath(home, "member", path, ErrHomeArchive); !errors.Is(err, ErrPathOutsideHome) {
			t.Errorf("external path %q: %v", path, err)
		}
	}
}

func TestScopedMutationsThroughAbsoluteDirectoryLink(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "real")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(home, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	previous := config.Current()
	snapshot := *previous
	snapshot.Members = map[string]*config.MemberConfig{"member": {HomeDirectory: home}}
	config.Publish(&snapshot)
	t.Cleanup(func() { config.Publish(previous) })

	item := filepath.Join(dir, "item.txt")
	if err := os.WriteFile(item, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewService()
	absPath, err := s.AbsPath("member", "/alias")
	if err != nil {
		t.Fatal(err)
	}
	files, err := s.FileList(absPath, "/alias")
	if err != nil || len(files) != 1 || files[0].Path != "/alias/item.txt" {
		t.Fatalf("list through alias: %v, %v", files, err)
	}

	if err := s.FileRename("member", "/alias/item.txt", "new/item.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(item); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rename left the source: %v", err)
	}
	moved := filepath.Join(dir, "new", "item.txt")
	if err := s.FileZip(t.Context(), "member", "/alias/new/item.txt"); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(moved + ".zip")
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	data, err := fs.ReadFile(archive, "item.txt")
	if err != nil || string(data) != "data" {
		t.Fatalf("ZIP entry: %q, %v", data, err)
	}

	if err := os.Symlink(moved, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := s.FileRename("member", "/alias/link", "/alias/renamed-link"); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(dir, "renamed-link")); err != nil || target != moved {
		t.Fatalf("rename did not preserve the symlink: %q, %v", target, err)
	}
	if err := s.FileDelete("member", "/alias/renamed-link"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "renamed-link")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("delete left the symlink: %v", err)
	}
	if data, err := os.ReadFile(moved); err != nil || string(data) != "data" {
		t.Fatalf("link operations changed its target: %q, %v", data, err)
	}
	if err := s.FileDelete("member", "/alias/new/item.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(moved); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("delete left the file: %v", err)
	}
}

func TestFileReadRejectsInvalidUTF8(t *testing.T) {
	s := NewService()
	dir := t.TempDir()
	valid := []byte("你好, text\n")
	for name, data := range map[string][]byte{
		"valid.txt":   valid,
		"invalid.txt": {'a', 0xff, 'b'},
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.FileRead(filepath.Join(dir, "valid.txt"))
	if err != nil || !bytes.Equal(got, valid) {
		t.Fatalf("UTF-8 text read failed: %q, %v", got, err)
	}
	if _, err := s.FileRead(filepath.Join(dir, "invalid.txt")); !errors.Is(err, helper.ErrBinary) {
		t.Fatalf("non-UTF8 text should be rejected for editing, got %v", err)
	}
}
