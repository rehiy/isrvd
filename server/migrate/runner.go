// Package migrate 提供历史配置格式及业务数据的迁移。
package migrate

import (
	"context"
	"errors"
	"fmt"

	"github.com/goccy/go-yaml"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/cstore"
)

// Version 是当前配置文件的迁移版本。
const Version = 2027010206

// DataSettings 是从已校验配置解析出的业务数据设置。
type DataSettings struct {
	RootDirectory string
	ContainerRoot string
	DataSecret    string
}

// 每个版本只负责配置或业务数据，控制流程由 Run 统一处理。
var migrations = [...]struct {
	version int
	config  func(map[string]any) error
	data    func(context.Context, cstore.Store, DataSettings) error
}{
	{version: 2027010201, config: v2027010201_normalize_config},
	{version: 2027010202, data: v2027010202_import_nodes},
	{version: 2027010203, data: v2027010203_upgrade_cron},
	{version: 2027010204, data: v2027010204_upgrade_remote},
	{version: 2027010205, data: v2027010205_compose_history},
	{version: 2027010206, data: v2027010206_move_rdp_trust},
}

// Run 校验配置并依次执行高于已保存版本的迁移。
func Run(ctx context.Context, store cstore.Store, key string, validate func([]byte, int) (DataSettings, error)) (*cstore.Document, error) {
	doc := cstore.NewDocument(store, key)
	raw, err := doc.Read(ctx, nil)
	if err != nil {
		return nil, err
	}
	data := raw
	if data == nil {
		data, err = cstore.ReadSource(ctx, store, key)
		if err != nil {
			return nil, err
		}
	}

	var header struct {
		Schema struct {
			Version int `yaml:"version"`
		} `yaml:"schema"`
	}
	if data != nil {
		if err := yaml.Unmarshal(data, &header); err != nil {
			return nil, err
		}
	}
	version := header.Schema.Version
	if version < 0 || version > Version {
		return nil, fmt.Errorf("不支持配置版本 %d，当前版本为 %d", version, Version)
	}
	if data == nil || version == Version {
		if _, err := validate(data, Version); err != nil {
			return nil, err
		}
		if raw == nil && data != nil {
			if err := doc.Set(ctx, data); err != nil {
				return nil, err
			}
		}
		return doc, nil
	}

	if err := runPending(ctx, store, doc, data, version, validate); err != nil {
		return nil, err
	}
	return doc, nil
}

func runPending(ctx context.Context, store cstore.Store, doc *cstore.Document, data []byte, version int, validate func([]byte, int) (DataSettings, error)) error {
	var conf map[string]any
	if err := yaml.Unmarshal(data, &conf); err != nil {
		return err
	}
	if conf == nil {
		conf = map[string]any{}
	}
	var dataStore cstore.Store
	var settings DataSettings
	startingVersion := version
	for _, step := range migrations {
		if version >= step.version {
			continue
		}
		if step.config != nil {
			if err := step.config(conf); err != nil {
				return fmt.Errorf("迁移配置版本 %d: %w", step.version, err)
			}
			// 后续步骤使用新配置中的业务数据目录。
			dataStore = nil
		} else {
			if dataStore == nil {
				var err error
				if version == startingVersion {
					settings, err = validate(data, version)
					if err != nil {
						return err
					}
				}
				dataStore, err = cstore.OpenData(store, settings.RootDirectory)
				if err != nil {
					return err
				}
			}
			if err := step.data(ctx, dataStore, settings); err != nil {
				return fmt.Errorf("迁移配置版本 %d: %w", step.version, err)
			}
		}

		// 配置和密钥随当前步骤一并持久化，供后续步骤和重试使用。
		schema, ok := conf["schema"].(map[string]any)
		if !ok {
			schema = map[string]any{}
			conf["schema"] = schema
		}
		schema["version"] = step.version
		next, err := yaml.Marshal(conf)
		if err != nil {
			return err
		}
		settings, err = validate(next, step.version)
		if err != nil {
			return err
		}
		if err := doc.Set(ctx, next); err != nil {
			return err
		}
		logman.Info("配置迁移已完成", "from", version, "to", step.version)
		version = step.version
	}
	return nil
}

// ─── 辅助函数 ───

// dataFile 读取已有业务文档或旧数据来源，应用当前步骤并条件保存。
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
