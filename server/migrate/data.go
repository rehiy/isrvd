package migrate

import (
	"context"
	"errors"
	"fmt"

	"github.com/goccy/go-yaml"

	"isrvd/pkgs/cstore"
)

// DataFile 在新业务数据键缺失时复制旧内容，保留旧值供回滚。
func DataFile[T any](ctx context.Context, store cstore.Store, key string) error {
	var legacy string
	switch key {
	case "remote-host.yml":
		legacy = "webssh-host.yml"
	case "remote-cred.yml":
		legacy = "webssh-cred.yml"
	case "cron-list.yml":
		legacy = "cron.yml"
	default:
		return nil
	}

	validate := func(data []byte) error {
		if data == nil {
			return nil
		}
		var value T
		return yaml.Unmarshal(data, &value)
	}
	target := cstore.NewDocument(store, key)
	data, err := target.Read(ctx, validate)
	if err != nil {
		return fmt.Errorf("读取迁移目标 %s: %w", key, err)
	}
	if data != nil {
		return nil
	}
	data, err = cstore.ReadSource(ctx, store, legacy)
	if err != nil {
		return fmt.Errorf("读取旧业务数据 %s: %w", legacy, err)
	}
	if data == nil {
		return nil
	}
	if err := validate(data); err != nil {
		return fmt.Errorf("校验旧业务数据 %s: %w", legacy, err)
	}
	if err := target.Set(ctx, data); err != nil && !errors.Is(err, cstore.ErrConflict) {
		return fmt.Errorf("迁移业务数据 %s: %w", key, err)
	}
	return nil
}
