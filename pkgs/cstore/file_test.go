package cstore

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileStoreRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	store, err := newFileStore(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}

	keys := []string{"", ".", "..", "../outside.yml", "nested/inside.yml", "/absolute.yml", "..\\outside.yml"}
	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			if _, err := store.Get(key); err == nil {
				t.Errorf("Get(%q) accepted an invalid file key", key)
			}
			if err := store.Set(key, []byte("unexpected")); err == nil {
				t.Errorf("Set(%q) accepted an invalid file key", key)
			}
			if err := store.CheckAndSet(key, nil, []byte("unexpected")); err == nil {
				t.Errorf("CheckAndSet(%q) accepted an invalid file key", key)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(dir, "outside.yml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid key wrote outside store directory: %v", err)
	}
}

func TestFileStoreAtomicUpdatesAndPermissions(t *testing.T) {
	dir := t.TempDir()
	store, err := newFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := store.Get("state.yml"); err != nil || data != nil {
		t.Fatalf("missing key: data=%q, err=%v", data, err)
	}
	if err := store.CheckAndSet("state.yml", nil, []byte("one")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "state.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("new key has mode %04o, want 0600", info.Mode().Perm())
	}
	if err := store.CheckAndSet("state.yml", nil, []byte("two")); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale missing-state baseline must conflict: %v", err)
	}
	if err := store.CheckAndSet("state.yml", []byte("one"), []byte("two")); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get("state.yml")
	if err != nil || string(got) != "two" {
		t.Fatalf("updated value: %q, err=%v", got, err)
	}
}

func TestFileStoreDirectoryAliases(t *testing.T) {
	dir := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		if errors.Is(err, os.ErrPermission) {
			t.Skipf("symbolic links unavailable: %v", err)
		}
		t.Fatal(err)
	}
	first, err := newFileStore(filepath.Join(alias, "new", "dir"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := newFileStore(filepath.Join(dir, "new", "dir"))
	if err != nil {
		t.Fatal(err)
	}
	if first.mu != second.mu {
		t.Fatal("directory alias has a different write lock")
	}
	key := "cron-list.yml"
	firstID, err := DataIdentity(first, key)
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := DataIdentity(second, key)
	if err != nil || firstID != secondID {
		t.Fatalf("directory alias has a different identity: %q, %q, %v", firstID, secondID, err)
	}
	if err := first.Set(key, []byte("written through directory alias")); err != nil {
		t.Fatal(err)
	}
	if data, err := second.Get(key); err != nil || string(data) != "written through directory alias" {
		t.Fatalf("write did not reach the canonical directory: %q, %v", data, err)
	}

	target := filepath.Join(dir, "target.yml")
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(first.baseDir, "link.yml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := first.Set("link.yml", []byte("updated")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatalf("file write replaced the symbolic link: %q, %v", got, err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "updated" {
		t.Fatalf("file write did not reach the symbolic link target: %q, %v", data, err)
	}
}

func TestCanonicalDirectoryRejectsInvalidPaths(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, filepath.Join(file, "child")} {
		if _, err := CanonicalDirectory(path); err == nil {
			t.Errorf("accepted non-directory %q", path)
		}
	}
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		if errors.Is(err, os.ErrPermission) {
			t.Skipf("symbolic links unavailable: %v", err)
		}
		t.Fatal(err)
	}
	dangling := filepath.Join(dir, "dangling")
	if err := os.Symlink(filepath.Join(dir, "missing"), dangling); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{loop, filepath.Join(loop, "missing"), dangling, filepath.Join(dangling, "child")} {
		if got, err := CanonicalDirectory(path); err == nil {
			t.Errorf("accepted broken symbolic link %q as %q", path, got)
		}
	}
}

func TestDocumentRejectsStaleAndInvalidReads(t *testing.T) {
	store, err := newFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, b := NewDocument(store, "state.yml"), NewDocument(store, "state.yml")
	ctx := t.Context()
	if err := a.Set(ctx, []byte("one")); !errors.Is(err, ErrNotLoaded) {
		t.Fatalf("unloaded Set must fail: %v", err)
	}
	if _, err := a.Read(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Read(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Set(ctx, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := b.Set(ctx, []byte("stale")); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale document must conflict: %v", err)
	}
	if _, err := b.Read(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Set(ctx, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Read(ctx, func([]byte) error {
		return errors.New("invalid payload")
	}); err == nil {
		t.Fatal("expected validation error")
	}
	if err := b.Set(ctx, []byte("overwrite")); !errors.Is(err, ErrNotLoaded) {
		t.Fatalf("failed validation must invalidate baseline: %v", err)
	}
}
