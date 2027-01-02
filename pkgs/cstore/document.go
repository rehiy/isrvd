package cstore

import (
	"bytes"
	"context"
	"errors"
	"sync"
)

var (
	// ErrConflict 表示写入时版本已变化，本次修改未保存。
	ErrConflict = errors.New("存储内容已变更，请重新加载后重试")
	// ErrNotLoaded 表示从未成功读取过内容，此时写入会覆盖未知数据。
	ErrNotLoaded = errors.New("存储尚未成功加载，禁止覆盖写入")
)

// Document 维护最近一次成功加载/提交的原始基线。
// 调用方仍负责串行化业务读改写；加载失败后禁止提交，提交失败保留旧基线。
// 不自动重试业务操作；提交保障取决于底层 Store。
type Document struct {
	store    Store
	key      string
	mu       sync.Mutex
	baseline []byte
	loaded   bool
}

// NewDocument 创建绑定到指定存储键的文档视图，不立即读取底层存储。
func NewDocument(store Store, key string) *Document {
	return &Document{store: store, key: key}
}

// Read 读取并验证文档。缺失时 validate 收到 nil。
// etcd 读写均受 ctx 和存储超时时间约束。
func (d *Document) Read(ctx context.Context, validate func([]byte) error) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.loaded = false
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := d.read(ctx, validate)
	if err != nil {
		return nil, err
	}
	d.baseline = bytes.Clone(data)
	d.loaded = true
	return data, nil
}

// read 读取并校验文档。
func (d *Document) read(ctx context.Context, validate func([]byte) error) ([]byte, error) {
	if store, ok := d.store.(*EtcdStore); ok {
		data, err := store.read(ctx, d.key)
		return validateValue(data, err, validate)
	}
	data, err := d.store.Get(d.key)
	return validateValue(data, err, validate)
}

// Set 仅在持久化内容仍与加载基线一致时提交，并将 ctx 传给 etcd。
func (d *Document) Set(ctx context.Context, data []byte) error {
	// nil 内容仍写入一个存在的空文档，不能把它记成缺失基线。
	if data == nil {
		data = []byte{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !d.loaded {
		return ErrNotLoaded
	}
	var err error
	if store, ok := d.store.(*EtcdStore); ok {
		err = store.checkAndSet(ctx, d.key, d.baseline, data)
	} else {
		err = d.store.CheckAndSet(d.key, d.baseline, data)
	}
	if err != nil {
		return err
	}
	d.baseline = bytes.Clone(data)
	return nil
}

// ─── 辅助函数 ───

// validateValue 在读取成功后执行可选校验。
func validateValue(data []byte, err error, validate func([]byte) error) ([]byte, error) {
	if err == nil && validate != nil {
		err = validate(data)
	}
	return data, err
}
