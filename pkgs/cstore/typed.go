package cstore

import (
	"fmt"
	"reflect"

	"github.com/goccy/go-yaml"
)

// TypedStore 在 Store 之上封装了 YAML 序列化/反序列化，
// 业务层通过类型化的值读写数据，由 TypedStore 处理字节与 YAML 转换。
type TypedStore[T any] struct {
	document *Document
}

// NewTypedWith 基于已打开的 Store 创建 TypedStore，多个 key 可共享同一后端连接。
func NewTypedWith[T any](s Store, key string) *TypedStore[T] {
	return &TypedStore[T]{document: NewDocument(s, key)}
}

// Get 读取并反序列化值。key 不存在时返回零值和 nil error。
func (t *TypedStore[T]) Get() (val T, err error) {
	_, err = t.document.Read(func(data []byte) error {
		val, err = decodeVal[T](data)
		return err
	})
	if err != nil {
		return val, fmt.Errorf("cstore: 加载 %s 失败: %w", t.document.key, err)
	}
	return val, nil
}

// Validate 校验值，不写入 fallback，也不改变写入基线。
func (t *TypedStore[T]) Validate() error {
	_, err := t.document.read(func(data []byte) error {
		_, err := decodeVal[T](data)
		return err
	}, false)
	if err != nil {
		return fmt.Errorf("cstore: 加载 %s 失败: %w", t.document.key, err)
	}
	return nil
}

// Set 序列化并按最近一次成功加载/提交的基线写入，未加载或冲突时拒绝保存。
func (t *TypedStore[T]) Set(val T) error {
	data, err := yaml.Marshal(val)
	if err != nil {
		return fmt.Errorf("cstore: 序列化 %s 失败: %w", t.document.key, err)
	}
	return t.document.Set(data)
}

// ─── 辅助函数 ───

// decodeVal 每次从零值开始解码，避免回退导入发生冲突时带入旧字段。
// T 为指针类型时自动分配内层对象，避免传 **T 给 go-yaml 导致类型不匹配。
func decodeVal[T any](data []byte) (val T, err error) {
	if data == nil {
		return val, nil
	}
	rv := reflect.ValueOf(&val).Elem() // *T → T
	if rv.Kind() == reflect.Pointer {
		rv.Set(reflect.New(rv.Type().Elem()))
		err = yaml.Unmarshal(data, rv.Interface())
	} else {
		err = yaml.Unmarshal(data, &val)
	}
	return val, err
}
