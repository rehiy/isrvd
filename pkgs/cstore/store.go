// Package cstore 提供统一的配置存储抽象，支持本地文件和 etcd 两种后端。
//
// key 语义：配置文件名（如 "config.yml"），FileStore 拼接到 base 目录；EtcdStore 在 OpenWithKey 场景使用 URI path 作为完整 key。
//
// Open 传入目录/前缀 URI：
//   - etcd://[user:pass@]host:port[,host:port][/key-or-prefix][?scheme=http&timeout=5s&fallback=/path/config.yml]
//   - file:///abs/dir 或 /abs/dir 或 rel/dir  → FileStore
//
// OpenWithKey 传入完整文件路径，自动拆分目录和文件名：
//   - /abs/path/to/config.yml 或 rel/config.yml  → FileStore
//   - file:///abs/path/to/config.yml             → FileStore
//   - etcd://...                                 → EtcdStore，key = URI path（必填）
package cstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EventType 变更事件类型
type EventType string

const (
	// EventPut 表示键被创建或更新。
	EventPut EventType = "PUT"
	// EventDelete 表示键被删除。
	EventDelete EventType = "DELETE"
)

// Event 配置变更事件
type Event struct {
	Key   string    // 变更的 key（文件名）
	Value []byte    // PUT 时为新值，DELETE 时为 nil
	Type  EventType // PUT | DELETE
}

// Store 配置存储接口。
// 方法不带 ctx，供 cstore 内部与兼容层使用；业务读写经 Document/TypedStore 传入调用方 ctx，
// etcd 实现在两者间都以存储超时兜底。
type Store interface {
	// Get 读取 key 对应的值，key 不存在时返回 nil, nil
	Get(key string) ([]byte, error)
	// Set 写入 key-value
	Set(key string, value []byte) error
	// CheckAndSet 比较原始值并写入；nil expected 表示不存在。
	// etcd 使用原子事务；文件后端仅在本进程协调。
	CheckAndSet(key string, expected, value []byte) error
	// Watch 监听 key 变更，ctx 取消时 channel 关闭；FileStore 返回 nil channel
	Watch(ctx context.Context, key string) <-chan Event
	// Close 释放资源
	Close() error
}

// Option 打开 Store 时的可选参数。
type Option func(*options)

// options 是打开存储时的可选参数，仅 etcd 使用。
type options struct {
	etcdUsername string
	etcdPassword string
}

// WithEtcdCredentials 为 etcd 后端指定认证信息；非空值覆盖 URI userinfo 中的对应字段。
// 文件后端忽略该选项。
func WithEtcdCredentials(username, password string) Option {
	return func(o *options) {
		o.etcdUsername, o.etcdPassword = username, password
	}
}

// Open 根据 URI 创建 Store，URI 指向目录（或 etcd 前缀）。
//
//   - etcd://...  → EtcdStore
//   - file://...  → FileStore（取 path 部分作为 base 目录）
//   - 其他        → FileStore（URI 直接作为 base 目录路径）
func Open(uri string, opts ...Option) (Store, error) {
	lower := strings.ToLower(uri)
	switch {
	case strings.HasPrefix(lower, "etcd://"):
		return newEtcdStore(uri, applyOptions(opts))
	case strings.HasPrefix(lower, "file://"):
		return newFileStore(strings.TrimPrefix(uri, "file://"))
	case strings.Contains(uri, "://"):
		return nil, fmt.Errorf("cstore: 不支持的存储 URI")
	default:
		return newFileStore(uri)
	}
}

// OpenData 根据已打开的配置存储派生业务数据存储。
// 文件后端使用 rootDir；etcd 后端复用连接，在配置 key 下存储业务数据，
// 仅在业务 key 不存在时从 rootDir 读取同名文件。连接生命周期由 source 管理。
func OpenData(source Store, rootDir string) (Store, error) {
	switch s := source.(type) {
	case *FileStore:
		return newFileStore(rootDir)
	case *EtcdStore:
		return &EtcdStore{
			client:  s.client,
			keyPath: s.keyPath,
			// 显式保留目录分隔符，避免带点的目录被 fallbackPath 误判为文件。
			fallback: strings.TrimRight(rootDir, `/\`) + string(filepath.Separator),
			timeout:  s.timeout,
		}, nil
	default:
		return nil, fmt.Errorf("cstore: 不支持派生业务数据存储: %T", source)
	}
}

// ReadSource 读取现有后端内容或本地 fallback，不执行回写。
func ReadSource(ctx context.Context, store Store, key string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if etcd, ok := store.(*EtcdStore); ok {
		data, err := etcd.read(ctx, key)
		if err != nil || data != nil || etcd.fallback == "" {
			return data, err
		}
		return etcd.readFallback(key)
	}
	return store.Get(key)
}

// DataIdentity 标识同一进程中的业务数据文档，不包含凭据或回退目录。
// 派生自同一配置存储的 etcd 连接共用身份。
func DataIdentity(store Store, key string) (string, error) {
	switch s := store.(type) {
	case *FileStore:
		name, err := s.path(key)
		if err != nil {
			return "", err
		}
		resolved, err := filepath.EvalSymlinks(name)
		if err == nil {
			name = resolved
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		return "file:" + name, nil
	case *EtcdStore:
		return fmt.Sprintf("etcd:%p:%s", s.client, s.etcdKey(key)), nil
	default:
		return "", fmt.Errorf("cstore: 无法标识业务数据存储: %T", store)
	}
}

// OpenWithKey 根据完整文件路径或 etcd URI 创建 Store，并返回对应的 key。
// 调用方无需自行解析 URI，直接将 ISRVD_CONFIG 等环境变量传入即可。
//
// 解析规则：
//   - etcd://...                → EtcdStore，key = URI path（必填）
//   - file:///path/to/file.yml  → FileStore(dir)，key = file.yml
//   - /path/to/file.yml         → FileStore(dir)，key = file.yml
//   - rel/file.yml              → FileStore(dir)，key = file.yml
func OpenWithKey(uri string, opts ...Option) (Store, string, error) {
	lower := strings.ToLower(uri)
	switch {
	case strings.HasPrefix(lower, "etcd://"):
		s, err := newEtcdStore(uri, applyOptions(opts))
		return s, "", err
	case strings.HasPrefix(lower, "file://"):
		uri = strings.TrimPrefix(uri, "file://")
	case strings.Contains(uri, "://"):
		return nil, "", fmt.Errorf("cstore: 不支持的存储 URI")
	}
	s, err := newFileStore(filepath.Dir(uri))
	return s, filepath.Base(uri), err
}

// ─── 辅助函数 ───

// applyOptions 合并可选参数。
func applyOptions(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}
