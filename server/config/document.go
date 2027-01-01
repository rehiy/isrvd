package config

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"
	"github.com/rehiy/libgo/logman"

	"isrvd/server/migrate"
)

// runningRoot 非空时，候选配置必须沿用启动时的数据目录。
func readSnapshot(ctx context.Context, saveMigration bool, runningRoot string) (*Snapshot, error) {
	var conf *Config
	raw, err := document.Read(ctx, func(data []byte) error {
		conf = &Config{}
		if data == nil {
			return nil
		}
		return yaml.Unmarshal(data, conf)
	})
	if err != nil {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	if raw == nil {
		logman.Warn("未找到配置文件", "key", storeKey)
		return nil, nil
	}

	migrated := applyMigrations(conf, raw)
	snapshot, err := buildSnapshot(conf)
	if err != nil {
		return nil, fmt.Errorf("构建配置快照失败: %w", err)
	}
	if runningRoot != "" && snapshot.Server.RootDirectory != runningRoot {
		return nil, errors.New("基础目录已变更，请重启服务使配置生效")
	}
	if !saveMigration {
		snapshot.revision = configRevision(raw)
		return snapshot, nil
	}
	if conf.Server == nil || conf.Server.JWTSecret != snapshot.Server.JWTSecret {
		if conf.Server == nil {
			conf.Server = &ServerConfig{}
		}
		conf.Server.JWTSecret = snapshot.Server.JWTSecret
		migrated = true
	}
	if conf.Server.DataSecret != snapshot.Server.DataSecret {
		conf.Server.DataSecret = snapshot.Server.DataSecret
		migrated = true
	}
	if migrated {
		data, marshalErr := yaml.Marshal(conf)
		if marshalErr != nil {
			return nil, fmt.Errorf("配置迁移序列化失败: %w", marshalErr)
		}
		if err := document.Set(ctx, data); err != nil {
			return nil, fmt.Errorf("配置迁移保存失败: %w", err)
		}
		raw = data
		logman.Info("配置已自动更新（配置迁移）")
	}
	snapshot.revision = configRevision(raw)
	return snapshot, nil
}

// applyMigrations 将历史配置值映射到当前配置结构。
func applyMigrations(conf *Config, data []byte) bool {
	migrated := false
	version := 0
	if conf.Schema != nil {
		version = conf.Schema.Version
	}
	if migrate.Schema(version) {
		conf.Schema = &SchemaConfig{Version: migrate.SchemaVersion}
		migrated = true
	}
	if conf.Server != nil {
		if secret := migrate.DataSecret(conf.Server.JWTSecret, conf.Server.DataSecret); secret != conf.Server.DataSecret {
			conf.Server.DataSecret = secret
			migrated = true
		}
	}
	for _, member := range conf.Members {
		if member == nil {
			continue
		}
		if password, changed := migrate.Password(member.Username, member.Password); changed {
			member.Password = password
			migrated = true
		}
	}
	if conf.THA == nil {
		if header, cidrs := migrate.THA(data); header != "" {
			conf.THA = &THAConfig{Enabled: true, HeaderName: header, TrustedCIDRs: cidrs}
			migrated = true
		}
	}
	if conf.Copilot == nil {
		if model, baseURL, apiKey, ok := migrate.Copilot(data); ok {
			conf.Copilot = &CopilotConfig{Model: model, BaseURL: baseURL, APIKey: apiKey}
			migrated = true
		}
	}
	return migrated || conf.Metrics != nil && migrate.Metrics(data)
}

// persistSnapshot 保存配置快照，并更新其版本标识。
func persistSnapshot(ctx context.Context, snapshot *Snapshot) error {
	data, err := yaml.Marshal(configForStorage(snapshot))
	if err != nil {
		return err
	}
	if err := document.Set(ctx, data); err != nil {
		return fmt.Errorf("保存配置失败: %w", err)
	}
	snapshot.revision = configRevision(data)
	return nil
}

// ─── 辅助函数 ───

// configForStorage 将运行时快照转换为存储结构，根目录下的绝对路径还原为相对路径。
func configForStorage(snapshot *Snapshot) *Config {
	root := snapshot.Server.RootDirectory
	// 仅复制需要还原路径的值，运行时快照保留绝对路径。
	docker := snapshot.Docker
	if docker != nil {
		storedDocker := *docker
		storedDocker.ContainerRoot = PathToRel(docker.ContainerRoot, root)
		docker = &storedDocker
	}
	members := make([]*MemberConfig, 0, len(snapshot.Members))
	for _, member := range snapshot.Members {
		if member != nil {
			storedMember := *member
			storedMember.HomeDirectory = PathToRel(member.HomeDirectory, root)
			members = append(members, &storedMember)
		}
	}
	slices.SortFunc(members, func(a, b *MemberConfig) int {
		return strings.Compare(a.Username, b.Username)
	})

	return &Config{
		Schema:      &SchemaConfig{Version: migrate.SchemaVersion},
		Server:      snapshot.Server,
		Password:    snapshot.Password,
		Passkey:     snapshot.Passkey,
		OIDC:        snapshot.OIDC,
		THA:         snapshot.THA,
		Copilot:     snapshot.Copilot,
		Notify:      snapshot.Notify,
		Apisix:      snapshot.Apisix,
		Caddy:       snapshot.Caddy,
		Docker:      docker,
		Monitor:     snapshot.Monitor,
		Metrics:     snapshot.Metrics,
		Marketplace: snapshot.Marketplace,
		Links:       snapshot.Links,
		Members:     members,
	}
}

// 版本仅可在同一次进程运行中比较，不能用来推测配置中的密钥。
var revisionKey = sync.OnceValue(func() []byte {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key) // 当前 Go 版本在系统随机源失败时终止进程。
	return key
})

// configRevision 计算配置内容的版本标识；使用 HMAC，避免由版本推测配置内容。
func configRevision(data []byte) string {
	mac := hmac.New(sha256.New, revisionKey())
	_, _ = mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}
