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
	"github.com/rehiy/libgo/secure"
)

// decodeSnapshot 仅解码当前版本配置。
func decodeSnapshot(data []byte) (*Snapshot, error) {
	return decodeSnapshotVersion(data, SchemaVersion)
}

func decodeSnapshotVersion(data []byte, version int) (*Snapshot, error) {
	if data == nil {
		return nil, nil
	}
	var conf Config
	if err := yaml.Unmarshal(data, &conf); err != nil {
		return nil, err
	}
	if conf.Schema == nil || conf.Schema.Version != version {
		return nil, errors.New("配置格式版本不匹配，请重启服务完成迁移")
	}
	if conf.Server == nil || len(strings.TrimSpace(conf.Server.JWTSecret)) < 32 || len(strings.TrimSpace(conf.Server.DataSecret)) < 32 {
		return nil, errors.New("配置密钥缺失或无效，请重启服务")
	}
	for _, member := range conf.Members {
		if member != nil && member.Password != "" && !secure.IsBcrypt(member.Password) {
			return nil, errors.New("配置包含未迁移的成员密码，请重启服务")
		}
	}
	snapshot, err := buildSnapshot(&conf)
	if err != nil {
		return nil, fmt.Errorf("构建配置快照失败: %w", err)
	}
	snapshot.revision = configRevision(data)
	return snapshot, nil
}

// runningRoot 非空时，候选配置必须沿用启动时的数据目录。
func readSnapshot(ctx context.Context, runningRoot string) (*Snapshot, error) {
	var snapshot *Snapshot
	raw, err := document.Read(ctx, func(data []byte) error {
		var err error
		snapshot, err = decodeSnapshot(data)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	if raw == nil {
		logman.Warn("未找到配置文件", "key", storeKey)
		return nil, nil
	}
	if runningRoot != "" && snapshot.Server.RootDirectory != runningRoot {
		return nil, errors.New("基础目录已变更，请重启服务使配置生效")
	}
	return snapshot, nil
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
		Schema:      &SchemaConfig{Version: SchemaVersion},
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
