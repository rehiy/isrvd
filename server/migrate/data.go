package migrate

import (
	"context"
	"errors"
	"fmt"

	"github.com/goccy/go-yaml"

	"isrvd/pkgs/cstore"
)

// dataFile 将当前或旧版数据转换为最新格式，保留旧值供回滚。
func dataFile[T any](ctx context.Context, store cstore.Store, key, legacy string, transform func(T) (bool, error)) error {
	var value T
	validate := func(data []byte) error {
		var zero T
		value = zero
		if data == nil {
			return nil
		}
		return yaml.Unmarshal(data, &value)
	}
	target := cstore.NewDocument(store, key)
	data, err := target.Read(ctx, validate)
	if err != nil {
		return fmt.Errorf("读取迁移目标 %s: %w", key, err)
	}
	changed := data == nil
	if changed {
		data, err = cstore.ReadSource(ctx, store, key)
		if err == nil && data == nil && legacy != "" {
			data, err = cstore.ReadSource(ctx, store, legacy)
		}
		if err != nil || data == nil {
			return err
		}
		if err := validate(data); err != nil {
			return fmt.Errorf("校验迁移数据 %s: %w", key, err)
		}
	}
	if transform != nil {
		modified, err := transform(value)
		if err != nil {
			return err
		}
		if modified {
			data, err = yaml.Marshal(value)
			if err != nil {
				return err
			}
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := target.Set(ctx, data); err != nil {
		if transform == nil && errors.Is(err, cstore.ErrConflict) {
			return nil
		}
		return fmt.Errorf("迁移业务数据 %s: %w", key, err)
	}
	return nil
}
