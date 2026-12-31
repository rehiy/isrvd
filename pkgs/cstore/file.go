package cstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// fileLocks 协调同目录的多个存储实例（仅限本进程）。
var fileLocks sync.Map

// FileStore 基于本地文件系统的配置存储。
// key 为文件名（如 "config.yml"），拼接到 baseDir 后得到完整路径。
type FileStore struct {
	baseDir string
	mu      *sync.RWMutex
}

// newFileStore 创建 FileStore，baseDir 为配置文件所在目录。
func newFileStore(baseDir string) (*FileStore, error) {
	if baseDir == "" {
		return nil, fmt.Errorf("cstore/file: baseDir 不能为空")
	}
	dir, err := CanonicalDirectory(baseDir)
	if err != nil {
		return nil, fmt.Errorf("cstore/file: 解析路径失败: %w", err)
	}
	lock, _ := fileLocks.LoadOrStore(dir, &sync.RWMutex{})
	return &FileStore{baseDir: dir, mu: lock.(*sync.RWMutex)}, nil
}

// CanonicalDirectory 返回目录的绝对路径，解析现存的符号链接，并允许尚未创建的目录后缀。
func CanonicalDirectory(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for prefix := abs; ; prefix = filepath.Dir(prefix) {
		resolved, err := filepath.EvalSymlinks(prefix)
		if err == nil {
			info, err := os.Stat(resolved)
			if err != nil {
				return "", err
			}
			if !info.IsDir() {
				return "", fmt.Errorf("%q 不是目录", prefix)
			}
			suffix, err := filepath.Rel(prefix, abs)
			if err != nil {
				return "", err
			}
			return filepath.Join(resolved, suffix), nil
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(prefix) == prefix {
			return "", err
		}
		// 已存在的悬空链接不是可以直接拼回的缺失目录。
		if _, statErr := os.Lstat(prefix); statErr == nil {
			return "", err
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return "", statErr
		}
	}
}

// Get 读取 key 对应文件内容，文件不存在时返回 nil, nil。
func (f *FileStore) Get(key string) ([]byte, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	return f.read(key)
}

// read 读取文件，不存在时返回 nil。
func (f *FileStore) read(key string) ([]byte, error) {
	p, err := f.path(key)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cstore/file: 读取 %s 失败: %w", key, err)
	}
	return data, nil
}

// Set 原子替换文件，保留现有权限；新文件使用 0600，自动创建目录。
func (f *FileStore) Set(key string, value []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.write(key, value)
}

// CheckAndSet 防止本进程中不同 Store 实例覆盖已变更的文件。
func (f *FileStore) CheckAndSet(key string, expected, value []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, err := f.read(key)
	if err != nil {
		return err
	}
	if (current == nil) != (expected == nil) || !bytes.Equal(current, expected) {
		return ErrConflict
	}
	return f.write(key, value)
}

// write 原子写入文件，保留原文件权限与符号链接。
func (f *FileStore) write(key string, value []byte) error {
	p, err := f.path(key)
	if err != nil {
		return err
	}
	// 保留已有符号链接的写入目标，避免原子替换把链接本身覆盖掉。
	if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(p)
		if err != nil {
			return err
		}
		p = target
	}
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	mode := os.FileMode(0600)
	if info, err := os.Stat(p); err == nil {
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(p), ".cstore-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = temp.Close()
		_ = os.Remove(temp.Name())
	}()
	if err := temp.Chmod(mode); err != nil {
		return err
	}
	if _, err := temp.Write(value); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), p)
}

// Watch 文件后端不支持变更监听，返回 nil（select 中永远阻塞，调用方可安全使用）。
func (f *FileStore) Watch(_ context.Context, _ string) <-chan Event {
	return nil
}

// Close 实现 Store；文件存储没有需要释放的资源。
func (f *FileStore) Close() error {
	return nil
}

// path 将 key 转换为文件路径，拒绝越出目录的 key。
func (f *FileStore) path(key string) (string, error) {
	// FileStore 的 key 是目录中的文件名；不能越过目录或隐式写入子目录。
	if key == "" || key == "." || !filepath.IsLocal(key) || filepath.Base(key) != key || strings.Contains(key, "\\") {
		return "", fmt.Errorf("cstore/file: 无效的文件 key %q", key)
	}
	return filepath.Join(f.baseDir, key), nil
}
