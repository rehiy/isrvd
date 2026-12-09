package filer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"isrvd/server/config"
)

// hookCancelContext 包装标准 context：首次 Err() 后由标准库 cancel 触发，
// 用于让 DirSize 遍历回调内观察到取消，同时保持 Context 契约（Done 关闭时 Err 非 nil）。
type hookCancelContext struct {
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	armed  bool
}

func newHookCancelContext() *hookCancelContext {
	ctx, cancel := context.WithCancel(context.Background())
	return &hookCancelContext{ctx: ctx, cancel: cancel}
}

func (c *hookCancelContext) Deadline() (time.Time, bool) { return c.ctx.Deadline() }
func (c *hookCancelContext) Done() <-chan struct{}       { return c.ctx.Done() }
func (c *hookCancelContext) Value(key any) any           { return c.ctx.Value(key) }
func (c *hookCancelContext) Err() error {
	c.mu.Lock()
	if c.armed {
		c.cancel()
	}
	c.armed = true
	c.mu.Unlock()
	return c.ctx.Err()
}

func (c *hookCancelContext) release() { c.cancel() }

func TestMemberHomeFallbackAndScopedPathEdges(t *testing.T) {
	fallback := memberHome("no-such-member")
	if want := filepath.Clean(filepath.Join(config.Current().Server.RootDirectory, "share")); fallback != want {
		t.Fatalf("memberHome fallback = %q, want %q", fallback, want)
	}

	if _, err := resolvePath(filepath.Join(t.TempDir(), "missing-home"), "member", "item"); !errors.Is(err, ErrPathOutsideHome) {
		t.Fatalf("resolvePath with missing home = %v", err)
	}

	home := t.TempDir()
	if _, err := scopedPath(home, "member", "../..", nil); !errors.Is(err, ErrPathOutsideHome) {
		t.Fatalf("escaping relative path = %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "plain"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := scopedPath(home, "member", "plain/sub/child", nil); err == nil {
		t.Fatal("path through a regular file accepted")
	}
}

func TestDirSizeCanceledDuringWalk(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "item"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := newHookCancelContext()
	defer ctx.release()
	if _, err := NewService().DirSize(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatalf("DirSize with mid-walk cancellation = %v", err)
	}
	if err := ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("wrapper context was not canceled: %v", err)
	}
}

func TestFileListMixedKindsSorting(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"b-file", "d-file"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a-dir", "c-dir"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	files, err := NewService().FileList(dir, "")
	if err != nil || len(files) != 4 {
		t.Fatalf("FileList = %+v (%v)", files, err)
	}
	var names []string
	for _, file := range files {
		names = append(names, file.Name)
	}
	if want := []string{"a-dir", "c-dir", "b-file", "d-file"}; !slices.Equal(names, want) {
		t.Fatalf("directory-first sorting = %v, want %v", names, want)
	}
}
