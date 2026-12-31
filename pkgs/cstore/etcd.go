package cstore

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rehiy/libgo/etcd"
	"github.com/rehiy/libgo/logman"
)

// EtcdStore 基于 etcd 的配置存储。
type EtcdStore struct {
	client   *etcd.Client
	keyPath  string // etcd key，如 "/app/config"
	fallback string // 可选：fallback YAML 文件路径，key 不存在时读取并写入 etcd
	timeout  time.Duration
}

// newEtcdStore 解析 URI 并连接 etcd，支持多个 endpoint。
func newEtcdStore(uri string, opt options) (*EtcdStore, error) {
	// url.Parse 不支持逗号分隔的多个 host:port，先取出 host 段，再用占位 host 解析其余部分
	rest := uri[len("etcd://"):]
	authority := rest[:strings.IndexAny(rest+"/", "/?")]
	userinfo, hosts := "", authority
	if before, after, ok := strings.CutLast(authority, "@"); ok {
		userinfo, hosts = before+"@", after
	}
	if hosts == "" {
		return nil, fmt.Errorf("cstore/etcd: URI 缺少 endpoints")
	}
	u, err := url.Parse("etcd://" + userinfo + "endpoints" + rest[len(authority):])
	if err != nil {
		return nil, fmt.Errorf("cstore/etcd: URI 解析失败: %w", err)
	}

	q := u.Query()
	scheme := strings.ToLower(strings.TrimSpace(q.Get("scheme")))
	if scheme == "" {
		scheme = "http"
	}
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("cstore/etcd: scheme 只能为 http 或 https")
	}

	var endpoints []string
	for host := range strings.SplitSeq(hosts, ",") {
		if host = strings.TrimSpace(host); host != "" {
			endpoints = append(endpoints, scheme+"://"+host)
		}
	}
	if len(endpoints) == 0 {
		return nil, fmt.Errorf("cstore/etcd: URI 缺少有效 endpoints")
	}

	timeout := 5 * time.Second
	if raw := q.Get("timeout"); raw != "" {
		if timeout, err = time.ParseDuration(raw); err != nil {
			return nil, fmt.Errorf("cstore/etcd: timeout 无效: %w", err)
		}
		if timeout <= 0 {
			return nil, fmt.Errorf("cstore/etcd: timeout 必须大于 0")
		}
	}

	username := u.User.Username()
	if opt.etcdUsername != "" {
		username = opt.etcdUsername
	}
	password, _ := u.User.Password()
	if opt.etcdPassword != "" {
		password = opt.etcdPassword
	}

	keyPath := u.Path
	if keyPath == "" || keyPath == "/" {
		return nil, fmt.Errorf("cstore/etcd: URI 缺少配置 key")
	}

	cli := etcd.New(etcd.Config{
		Endpoints:   endpoints,
		Username:    username,
		Password:    password,
		DialTimeout: timeout,
	})

	return &EtcdStore{
		client:   cli,
		keyPath:  keyPath,
		fallback: q.Get("fallback"),
		timeout:  timeout,
	}, nil
}

// Get 读取 key 对应的值；etcd 中不存在时若配置了 fallback 文件则读取并回写。
func (e *EtcdStore) Get(key string) ([]byte, error) {
	return e.get(context.Background(), key, nil)
}

// get 读取键值；键不存在时用校验通过的本地回退文件初始化该键。
func (e *EtcdStore) get(ctx context.Context, key string, validate func([]byte) error) ([]byte, error) {
	data, err := e.read(ctx, key)
	if err != nil || data != nil || e.fallback == "" {
		return validateValue(data, err, validate)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err = e.readFallback(key)
	data, err = validateValue(data, err, validate)
	if err != nil || data == nil {
		return data, err
	}
	err = e.checkAndSet(ctx, key, nil, data)
	if errors.Is(err, ErrConflict) {
		data, err := e.read(ctx, key)
		return validateValue(data, err, validate)
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

// read 只读取后端；提交前检查不得触发 fallback 回写。
func (e *EtcdStore) read(parent context.Context, key string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, e.timeout)
	defer cancel()

	val, exists, err := e.client.Lookup(ctx, e.etcdKey(key))
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	if exists {
		return []byte(val), nil
	}

	return nil, nil
}

// readFallback 读取本地回退文件，不存在时返回 nil。
func (e *EtcdStore) readFallback(key string) ([]byte, error) {
	data, err := os.ReadFile(e.fallbackPath(key))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cstore/etcd: 读取 fallback %s 失败: %w", key, err)
	}
	return data, nil
}

// Set 写入 key-value。
func (e *EtcdStore) Set(key string, value []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), e.timeout)
	defer cancel()

	return e.client.Put(ctx, e.etcdKey(key), string(value))
}

// CheckAndSet 使用 etcd 事务进行跨实例的值比较与条件写入。
func (e *EtcdStore) CheckAndSet(key string, expected, value []byte) error {
	return e.checkAndSet(context.Background(), key, expected, value)
}

// checkAndSet 仅在当前值与 expected 一致时写入，否则返回冲突错误。
func (e *EtcdStore) checkAndSet(parent context.Context, key string, expected, value []byte) error {
	if err := parent.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, e.timeout)
	defer cancel()
	matched, err := e.client.CompareAndPut(ctx, e.etcdKey(key), expected, value)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return err
	}
	if !matched {
		return ErrConflict
	}
	return nil
}

// Watch 将 etcd 最新状态转换为存储事件，ctx 取消时停止。
func (e *EtcdStore) Watch(ctx context.Context, key string) <-chan Event {
	out := make(chan Event, 8)
	events, errs := e.client.Watch(ctx, e.etcdKey(key))
	go func() {
		defer close(out)
		for {
			select {
			case <-ctx.Done():
				return
			case err, ok := <-errs:
				if !ok {
					errs = nil
				} else {
					logman.Warn("cstore: Watch 错误", "key", key, "error", err)
				}
			case state, ok := <-events:
				if !ok {
					return
				}
				event := Event{Key: key, Type: EventDelete}
				if state.Type == "PUT" {
					event.Type, event.Value = EventPut, []byte(state.Value)
				}
				select {
				case out <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out
}

// Close 释放资源。
func (e *EtcdStore) Close() error {
	return nil
}

// etcdKey 返回完整的 etcd 键，key 为空时为根键。
func (e *EtcdStore) etcdKey(key string) string {
	if key == "" {
		return e.keyPath
	}
	return strings.TrimSuffix(e.keyPath, "/") + "/" + key
}

// fallbackPath 返回回退文件路径；回退配置为文件时直接使用。
func (e *EtcdStore) fallbackPath(key string) string {
	if key == "" || filepath.Ext(e.fallback) != "" {
		return e.fallback
	}
	return filepath.Join(e.fallback, key)
}
