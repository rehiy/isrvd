package migrate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/goccy/go-yaml"

	"isrvd/pkgs/compose"
	"isrvd/pkgs/cstore"
)

// v2027010205_compose_history 将旧版集中式部署历史和内嵌快照迁至项目目录。
func v2027010205_compose_history(ctx context.Context, source cstore.Store, settings DataSettings) error {
	root := settings.ContainerRoot
	if root == "" {
		return nil
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || compose.ProjectNameValidate(entry.Name()) != nil {
			continue
		}
		for _, target := range []string{"docker", "swarm"} {
			if err := composeProjectHistory(ctx, source, filepath.Join(root, entry.Name()), target, entry.Name()); err != nil {
				return fmt.Errorf("迁移 %s/%s 部署历史: %w", target, entry.Name(), err)
			}
		}
	}
	return nil
}

func composeProjectHistory(ctx context.Context, source cstore.Store, dir, target, name string) error {
	file := ".isrvd-history-" + target + ".yml"
	index, err := historyDocument(dir, file)
	if err != nil {
		return err
	}
	var records []map[string]any
	validate := func(data []byte) error {
		records = nil
		if data == nil {
			return nil
		}
		return yaml.Unmarshal(data, &records)
	}
	raw, err := index.Read(ctx, validate)
	if err != nil {
		return err
	}
	changed := false
	if raw == nil {
		legacy := fmt.Sprintf("compose-%x.yml", sha256.Sum256([]byte(target+":"+name)))
		raw, err = cstore.ReadSource(ctx, source, legacy)
		if err != nil || raw == nil {
			return err
		}
		if err := validate(raw); err != nil {
			return err
		}
		changed = true
	}
	for _, record := range records {
		snapshot, _ := record["snapshot"].(string)
		if snapshot == "" {
			continue
		}
		id, _ := record["id"].(string)
		if err := compose.ProjectNameValidate(id); err != nil {
			return err
		}
		version, err := historyDocument(dir, "compose."+target+"-"+id)
		if err != nil {
			return err
		}
		var existing map[string]any
		value, err := version.Read(ctx, func(data []byte) error {
			if data == nil {
				return nil
			}
			return yaml.Unmarshal(data, &existing)
		})
		if err != nil {
			return err
		}
		if value == nil {
			data, err := yaml.Marshal(record)
			if err != nil {
				return err
			}
			if err := version.Set(ctx, data); err != nil {
				return err
			}
		} else if existing["id"] != id || existing["snapshot"] != snapshot {
			return fmt.Errorf("历史版本文件已存在且内容不一致")
		}
		record["hasSnapshot"] = true
		delete(record, "snapshot")
		changed = true
	}
	if !changed {
		return nil
	}
	data, err := yaml.Marshal(records)
	if err != nil {
		return err
	}
	return index.Set(ctx, data)
}

func historyDocument(dir, file string) (*cstore.Document, error) {
	if info, err := os.Lstat(filepath.Join(dir, file)); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("历史配置必须为普通文件")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	local, err := cstore.Open(dir)
	if err != nil {
		return nil, err
	}
	return cstore.NewDocument(local, file), nil
}
