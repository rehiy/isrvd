package webssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkg/sftp"
)

// sftpHookReader 在最后一次读取（EOF）时触发一次钩子，用于制造 SFTP 上传期间的竞态。
type sftpHookReader struct {
	data []byte
	hook func()
}

func (r *sftpHookReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		if r.hook != nil {
			r.hook()
			r.hook = nil
		}
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestSFTPWriteExistingTargets(t *testing.T) {
	s, hostID, dir := newWebsshService(t)
	ctx := context.Background()
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("target.txt", link); err != nil {
		t.Fatal(err)
	}
	if err := s.SFTPWrite(ctx, hostID, link, "new"); err != nil {
		t.Fatalf("write through symlink = %v", err)
	}
	if data, err := os.ReadFile(link); err != nil || string(data) != "new" {
		t.Fatalf("uploaded content = %q (%v)", data, err)
	}

	if err := s.SFTPWrite(ctx, hostID, dir, "content"); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("directory target = %v", err)
	}

	dangling := filepath.Join(dir, "dangling.txt")
	if err := os.Symlink("missing.txt", dangling); err != nil {
		t.Fatal(err)
	}
	if err := s.SFTPWrite(ctx, hostID, dangling, "content"); err == nil {
		t.Fatal("dangling symlink accepted as upload target")
	}
}

func TestSFTPWriteStagingFailures(t *testing.T) {
	s, hostID, dir := newWebsshService(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(dir, "plain.txt"), []byte("plain"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, target, want string
	}{
		{"missing staging directory", filepath.Join(dir, "missing-dir", "file.txt"), "创建文件失败"},
		// 路径中含普通文件时 Lstat 返回非 os.ErrNotExist 错误，应在详情检查阶段直接失败。
		{"non-directory path component", filepath.Join(dir, "plain.txt", "file.txt"), "not a directory"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := s.withSFTP(ctx, hostID, func(conn *sftp.Client) error {
				return s.sftpWrite(ctx, hostID, conn, tt.target, strings.NewReader("x"), 1, false)
			})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("staging failure = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestSFTPWriteRenameRace(t *testing.T) {
	s, hostID, dir := newWebsshService(t)
	ctx := context.Background()
	for _, createOnly := range []bool{false, true} {
		name := filepath.Join(dir, fmt.Sprintf("race-%v.txt", createOnly))
		// SSH_FXP_RENAME 不允许覆盖已存在目标，制造上传期间出现的同名文件竞态。
		reader := &sftpHookReader{data: []byte("payload"), hook: func() {
			if err := os.WriteFile(name, []byte("concurrent"), 0644); err != nil {
				t.Fatalf("race fixture: %v", err)
			}
		}}
		err := s.withSFTP(ctx, hostID, func(conn *sftp.Client) error {
			return s.sftpWrite(ctx, hostID, conn, name, reader, int64(len("payload")), createOnly)
		})
		if createOnly {
			if !errors.Is(err, os.ErrExist) {
				t.Fatalf("create-only race = %v", err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "重命名失败") {
			t.Fatalf("overwrite race = %v", err)
		}
		if data, err := os.ReadFile(name); err != nil || string(data) != "concurrent" {
			t.Fatalf("racing file was overwritten: %q (%v)", data, err)
		}
	}
}

func TestSFTPWriteCanceledContextAndCleanup(t *testing.T) {
	s, hostID, dir := newWebsshService(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	name := filepath.Join(dir, "cancelled.txt")
	err := s.withSFTP(context.Background(), hostID, func(conn *sftp.Client) error {
		return s.sftpWrite(cancelled, hostID, conn, name, strings.NewReader("data"), 4, false)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled write = %v", err)
	}
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged file survived cancellation: %v", err)
	}

	// 清理连接不可用且临时目录非空时，清理失败只记录告警（走 sftp_write.go 的 Warn 分支），
	// 目标目录应保持不变，且调用方不受影响。
	staged := filepath.Join(dir, "cleanup-fail-dir")
	if err := os.Mkdir(staged, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, "child"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.withSFTP(context.Background(), hostID, func(conn *sftp.Client) error {
		s.removeSFTPTemp(context.Background(), "missing-host", conn, staged)
		return nil
	}); err != nil {
		t.Fatalf("cleanup affected the caller: %v", err)
	}
	entries, err := os.ReadDir(staged)
	if err != nil || len(entries) != 1 || entries[0].Name() != "child" {
		t.Fatalf("cleanup failure did not leave the staged directory intact: %v (%v)", entries, err)
	}
}
