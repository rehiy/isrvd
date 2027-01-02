package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/goccy/go-yaml"

	"isrvd/pkgs/cstore"
	"isrvd/pkgs/helper"
)

// dataFile 将当前或旧版数据转换为最新格式，保留旧值供回滚。
func dataFile[T any](ctx context.Context, store cstore.Store, key string, transform func(T) (bool, error)) error {
	var legacy string
	switch key {
	case "remote-host.yml":
		legacy = "webssh-host.yml"
	case "remote-cred.yml":
		legacy = "webssh-cred.yml"
	case "cron-list.yml":
		legacy = "cron.yml"
	}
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

// Data 完成启动阶段的业务文件、任务类型及凭据格式迁移。
func Data(ctx context.Context, source cstore.Store, root, containerRoot, secret string) error {
	store, err := cstore.OpenData(source, root)
	if err != nil {
		return err
	}
	if err := dataFile[[]map[string]any](ctx, store, "node-list.yml", nil); err != nil {
		return err
	}
	aead, err := helper.NewSecretAEAD("isrvd-webssh", secret)
	if err != nil {
		return err
	}
	for _, key := range []string{"cron-list.yml", "remote-host.yml", "remote-cred.yml"} {
		err := dataFile(ctx, store, key, func(rows []map[string]any) (bool, error) {
			changed := false
			for _, row := range rows {
				if key == "cron-list.yml" {
					kind, _ := row["type"].(string)
					container, _ := row["container"].(string)
					image, _ := row["image"].(string)
					if current := cronType(kind, container, image); current != kind {
						row["type"] = current
						changed = true
					}
					continue
				}
				if row["protocol"] == "ssh" {
					delete(row, "protocol")
					changed = true
				}
				for _, field := range []string{"password", "privateKey"} {
					value, _ := row[field].(string)
					if value == "" || strings.HasPrefix(value, helper.SecretPrefix) {
						continue
					}
					sealed, err := helper.SealSecret(aead, value)
					if err != nil {
						return false, err
					}
					row[field] = sealed
					changed = true
				}
			}
			return changed, nil
		})
		if err != nil {
			return fmt.Errorf("迁移 %s: %w", key, err)
		}
	}
	return composeHistory(ctx, store, containerRoot)
}
