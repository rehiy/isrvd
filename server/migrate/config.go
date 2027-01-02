// Package migrate 提供历史配置格式及业务数据的迁移。
package migrate

import (
	"context"
	"fmt"

	"github.com/goccy/go-yaml"
	"github.com/rehiy/libgo/logman"

	"isrvd/pkgs/cstore"
)

const (
	configVersion         = 2027010201
	composeHistoryVersion = 2027010205
	rdpTrustVersion       = 2027010206
)

// Version 是当前配置文件的迁移版本。
const Version = rdpTrustVersion

// DataSettings 是从已校验配置解析出的业务数据设置。
type DataSettings struct {
	RootDirectory string
	ContainerRoot string
	DataSecret    string
}

var dataMigrations = [...]struct {
	version int
	run     func(context.Context, cstore.Store, DataSettings) error
}{
	{2027010202, v2027010202_import_nodes},
	{2027010203, v2027010203_upgrade_cron},
	{2027010204, v2027010204_upgrade_remote},
	{composeHistoryVersion, v2027010205_compose_history},
	{rdpTrustVersion, v2027010206_move_rdp_trust},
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

	conf := map[string]any{}
	if err := yaml.Unmarshal(data, &conf); err != nil {
		return nil, err
	}
	if conf == nil {
		conf = map[string]any{}
	}
	schema, ok := conf["schema"].(map[string]any)
	if !ok {
		schema = map[string]any{}
		conf["schema"] = schema
	}

	var settings DataSettings
	saveVersion := func(next int) error {
		schema["version"] = next
		data, err := yaml.Marshal(conf)
		if err != nil {
			return err
		}
		settings, err = validate(data, next)
		if err != nil {
			return err
		}
		if err := doc.Set(ctx, data); err != nil {
			return err
		}
		logman.Info("配置迁移已完成", "from", version, "to", next)
		version = next
		return nil
	}

	if version < configVersion {
		if err := v2027010201_normalize_config(conf); err != nil {
			return nil, fmt.Errorf("迁移配置版本 %d: %w", configVersion, err)
		}
		// 数据迁移前先持久化密钥，避免中断重试时重新生成。
		if err := saveVersion(configVersion); err != nil {
			return nil, err
		}
	} else {
		settings, err = validate(data, version)
		if err != nil {
			return nil, err
		}
	}

	dataStore, err := cstore.OpenData(store, settings.RootDirectory)
	if err != nil {
		return nil, err
	}
	for _, step := range dataMigrations {
		if version >= step.version {
			continue
		}
		if err := step.run(ctx, dataStore, settings); err != nil {
			return nil, fmt.Errorf("迁移配置版本 %d: %w", step.version, err)
		}
		if err := saveVersion(step.version); err != nil {
			return nil, err
		}
	}
	return doc, nil
}
