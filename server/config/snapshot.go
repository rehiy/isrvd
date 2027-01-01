package config

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/goccy/go-yaml"

	"isrvd/pkgs/helper"
)

// current 是当前生效的配置快照，整体替换、不原地修改。
var current atomic.Pointer[Snapshot]

// Snapshot 是一次完整、发布后只读的运行时配置。
type Snapshot struct {
	Server      *ServerConfig            `yaml:"server"`
	Password    *PasswordConfig          `yaml:"password"`
	Passkey     *PasskeyConfig           `yaml:"passkey"`
	OIDC        *OIDCConfig              `yaml:"oidc"`
	THA         *THAConfig               `yaml:"tha"`
	Copilot     *CopilotConfig           `yaml:"copilot"`
	Notify      *NotifyConfig            `yaml:"notify"`
	Apisix      *ApisixConfig            `yaml:"apisix"`
	Caddy       *CaddyConfig             `yaml:"caddy"`
	Docker      *DockerConfig            `yaml:"docker"`
	Monitor     *MonitorConfig           `yaml:"monitor"`
	Metrics     *MetricsConfig           `yaml:"metrics"`
	Marketplace *MarketplaceConfig       `yaml:"marketplace"`
	Links       []*LinkConfig            `yaml:"links"`
	Members     map[string]*MemberConfig `yaml:"members"`
	revision    string
}

// Revision 标识当前进程读取或保存的配置版本；没有持久化版本时为空。
func (s *Snapshot) Revision() string { return s.revision }

// init 写入空配置快照，保证加载前调用 Current 也不会返回 nil。
func init() {
	snapshot, err := buildSnapshot(&Config{})
	if err != nil {
		panic(err)
	}
	current.Store(snapshot)
}

// Current 返回当前不可变配置快照。调用方不得修改返回值及其嵌套对象。
func Current() *Snapshot {
	return current.Load()
}

// Publish 发布已经完整校验的配置快照。
func Publish(snapshot *Snapshot) {
	if snapshot != nil {
		current.Store(snapshot)
	}
}

// buildSnapshot 从原始配置构建独立的运行时快照。
func buildSnapshot(conf *Config) (*Snapshot, error) {
	if conf == nil {
		return nil, fmt.Errorf("配置不能为空")
	}
	cloned, err := cloneYAML(conf)
	if err != nil {
		return nil, err
	}

	snapshot := &Snapshot{
		Server:      cloned.Server,
		Password:    cloned.Password,
		Passkey:     cloned.Passkey,
		OIDC:        cloned.OIDC,
		THA:         cloned.THA,
		Copilot:     cloned.Copilot,
		Notify:      cloned.Notify,
		Apisix:      cloned.Apisix,
		Caddy:       cloned.Caddy,
		Docker:      cloned.Docker,
		Monitor:     cloned.Monitor,
		Metrics:     cloned.Metrics,
		Marketplace: cloned.Marketplace,
		Links:       cloned.Links,
		Members:     make(map[string]*MemberConfig, len(cloned.Members)),
	}
	for _, member := range cloned.Members {
		if member == nil {
			continue
		}
		if member.Username == "" {
			return nil, fmt.Errorf("成员用户名不能为空")
		}
		if _, exists := snapshot.Members[member.Username]; exists {
			return nil, fmt.Errorf("成员用户名重复: %s", member.Username)
		}
		snapshot.Members[member.Username] = member
	}
	if err := normalizeSnapshot(snapshot); err != nil {
		return nil, err
	}
	if err := validateSnapshot(snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// cloneSnapshot 深拷贝快照，nil 时返回空配置的快照。
func cloneSnapshot(snapshot *Snapshot) (*Snapshot, error) {
	if snapshot == nil {
		return buildSnapshot(&Config{})
	}
	return cloneYAML(snapshot)
}

// validateSnapshot 校验快照中的密钥、登录方式等配置。
func validateSnapshot(snapshot *Snapshot) error {
	if IsAgent() && snapshot.THA.Enabled {
		return fmt.Errorf("%w：受控模式不能启用代理 Header 登录", ErrInvalidClusterConfig)
	}
	if len(strings.TrimSpace(snapshot.Server.DataSecret)) < 32 {
		return fmt.Errorf("数据加密密钥必须至少 32 个字符")
	}
	if len(strings.TrimSpace(snapshot.Server.JWTSecret)) < 32 {
		return fmt.Errorf("JWT 密钥长度不能少于 32 个字符")
	}
	if snapshot.Passkey.Enabled {
		if strings.TrimSpace(snapshot.Passkey.RPName) == "" {
			return fmt.Errorf("Passkey rpName 不能为空")
		}
		rpID := strings.TrimSpace(snapshot.Passkey.RPID)
		if rpID == "" || strings.Contains(rpID, "://") || strings.ContainsAny(rpID, "/?#") {
			return fmt.Errorf("Passkey rpId 必须是合法的域名或 IP 地址")
		}
		if len(snapshot.Passkey.RPOrigins) == 0 {
			return fmt.Errorf("Passkey rpOrigins 不能为空")
		}
		for _, origin := range snapshot.Passkey.RPOrigins {
			if _, err := parseHTTPURL("Passkey rpOrigin", origin); err != nil {
				return err
			}
		}
	}
	if snapshot.OIDC.Enabled {
		if snapshot.OIDC.ClientID == "" {
			return fmt.Errorf("OIDC clientId 不能为空")
		}
		if _, err := parseHTTPURL("OIDC issuerUrl", snapshot.OIDC.IssuerURL); err != nil {
			return err
		}
		if _, err := parseHTTPURL("OIDC redirectUrl", snapshot.OIDC.RedirectURL); err != nil {
			return err
		}
	}
	if snapshot.Password.Disabled && !snapshot.Passkey.Enabled && !snapshot.OIDC.Enabled && !snapshot.THA.Enabled {
		return fmt.Errorf("至少需要启用一种登录方式")
	}

	snapshot.Docker.Registries = slices.DeleteFunc(snapshot.Docker.Registries, func(registry *DockerRegistry) bool {
		return registry == nil
	})
	for username, member := range snapshot.Members {
		if member == nil {
			delete(snapshot.Members, username)
			continue
		}
		if username == "" || member.Username == "" || username != member.Username {
			return fmt.Errorf("成员用户名无效: %q", username)
		}
		member.Passkeys = slices.DeleteFunc(member.Passkeys, func(passkey *PasskeyCredential) bool {
			return passkey == nil
		})
	}
	return nil
}

// normalizeSnapshot 补全默认值，缺失的密钥自动生成。
func normalizeSnapshot(snapshot *Snapshot) error {
	snapshot.Server = ServerNormalize(snapshot.Server)
	if strings.TrimSpace(snapshot.Server.JWTSecret) == "" || snapshot.Server.JWTSecret == "your-jwt-secret" {
		secret, err := generateJWTSecret()
		if err != nil {
			return err
		}
		snapshot.Server.JWTSecret = secret
	}
	if snapshot.Server.DataSecret == "" {
		secret, err := generateJWTSecret()
		if err != nil {
			return fmt.Errorf("生成数据加密密钥失败: %w", err)
		}
		snapshot.Server.DataSecret = secret
	}
	snapshot.Password = normalizePassword(snapshot.Password)
	snapshot.Passkey = normalizePasskey(snapshot.Passkey)
	snapshot.OIDC = normalizeOIDC(snapshot.OIDC)
	snapshot.THA = normalizeTHA(snapshot.THA)
	if snapshot.Copilot == nil {
		snapshot.Copilot = &CopilotConfig{}
	}
	if err := ValidateNotifyUpdate(snapshot.Notify); err != nil {
		return err
	}
	snapshot.Notify = normalizeNotify(snapshot.Notify)
	if snapshot.Apisix == nil {
		snapshot.Apisix = &ApisixConfig{}
	}
	if snapshot.Caddy == nil {
		snapshot.Caddy = &CaddyConfig{}
	}
	if snapshot.Docker == nil {
		snapshot.Docker = &DockerConfig{}
	}
	snapshot.Docker.ContainerRoot = PathToAbs(snapshot.Docker.ContainerRoot, snapshot.Server.RootDirectory)
	snapshot.Monitor = normalizeMonitor(snapshot.Monitor)
	if snapshot.Metrics == nil {
		metrics := defaultMetricsConfig()
		snapshot.Metrics = &metrics
	}
	if snapshot.Marketplace == nil {
		snapshot.Marketplace = &MarketplaceConfig{}
	}
	if snapshot.Members == nil {
		snapshot.Members = map[string]*MemberConfig{}
	}
	for _, member := range snapshot.Members {
		if member != nil {
			member.HomeDirectory = PathToAbs(member.HomeDirectory, snapshot.Server.RootDirectory)
		}
	}
	return nil
}

// ─── 辅助函数 ───

// cloneYAML 通过 YAML 编解码深拷贝配置。
func cloneYAML[T any](value *T) (*T, error) {
	buf, err := yaml.Marshal(value)
	if err != nil {
		return nil, err
	}
	var cloned T
	if err := yaml.Unmarshal(buf, &cloned); err != nil {
		return nil, err
	}
	return &cloned, nil
}

// parseHTTPURL 校验并返回带主机的 HTTP(S) 绝对地址（不含用户信息）；name 用于错误提示。
func parseHTTPURL(name, value string) (*url.URL, error) {
	parsed, err := url.ParseRequestURI(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
		return nil, fmt.Errorf("%s 必须是合法的 HTTP(S) 绝对地址", name)
	}
	return parsed, nil
}

// generateJWTSecret 生成 32 字节随机密钥，JWT 与数据加密共用此格式。
func generateJWTSecret() (string, error) {
	secret, err := helper.RandomSecret()
	if err != nil {
		return "", fmt.Errorf("生成 JWT 密钥失败: %w", err)
	}
	return secret, nil
}
