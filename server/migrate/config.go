// Package migrate 提供历史配置格式及业务数据的迁移。
package migrate

import (
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/secure"
)

// SchemaVersion 是当前配置格式版本。
const SchemaVersion = 2

// Schema 判断配置格式是否需要升级。
func Schema(version int) bool {
	if version == SchemaVersion {
		return false
	}
	logman.Info("配置格式版本已更新", "from", version, "to", SchemaVersion)
	return true
}

// DataSecret 沿用旧版 JWT 密钥作为持久化加密密钥。
func DataSecret(jwtSecret, dataSecret string) string {
	if dataSecret == "" && len(strings.TrimSpace(jwtSecret)) >= 32 {
		return jwtSecret
	}
	return dataSecret
}

// Password 将明文密码转换为 bcrypt 哈希。
func Password(username, password string) (string, bool) {
	if password == "" || secure.IsBcrypt(password) {
		return password, false
	}
	hashed, err := secure.BcryptHash(password)
	if err != nil {
		logman.Warn("密码加密失败", "username", username, "error", err)
		return password, false
	}
	logman.Info("密码已自动迁移为加密格式", "username", username)
	return hashed, true
}

// THA 读取旧版 server 中的代理认证字段。
func THA(data []byte) (string, []string) {
	var legacy struct {
		Server *struct {
			ProxyHeaderName   string   `yaml:"proxyHeaderName"`
			ProxyTrustedCIDRs []string `yaml:"proxyTrustedCIDRs"`
		} `yaml:"server"`
	}
	if err := yaml.Unmarshal(data, &legacy); err != nil || legacy.Server == nil || legacy.Server.ProxyHeaderName == "" {
		return "", nil
	}
	logman.Info("检测到旧版 proxy 认证配置，自动迁移至 tha 配置段",
		"headerName", legacy.Server.ProxyHeaderName,
		"trustedCIDRs", legacy.Server.ProxyTrustedCIDRs,
	)
	return legacy.Server.ProxyHeaderName, legacy.Server.ProxyTrustedCIDRs
}

// Copilot 读取旧版 agent 配置段。
func Copilot(data []byte) (model, baseURL, apiKey string, ok bool) {
	var legacy struct {
		Agent *struct {
			Model   string `yaml:"model"`
			BaseURL string `yaml:"baseUrl"`
			APIKey  string `yaml:"apiKey"`
		} `yaml:"agent"`
	}
	if err := yaml.Unmarshal(data, &legacy); err != nil || legacy.Agent == nil {
		return "", "", "", false
	}
	agent := legacy.Agent
	if agent.Model == "" && agent.BaseURL == "" && agent.APIKey == "" {
		return "", "", "", false
	}
	logman.Info("检测到旧版 agent 配置段，自动迁移至 copilot 配置段",
		"model", agent.Model, "baseUrl", agent.BaseURL,
	)
	return agent.Model, agent.BaseURL, agent.APIKey, true
}

// Metrics 判断旧指标开关是否需要以 enabled 字段重新持久化。
func Metrics(data []byte) bool {
	var legacy struct {
		Metrics *struct {
			HostDisabled       *bool `yaml:"hostDisabled"`
			ContainersDisabled *bool `yaml:"containersDisabled"`
		} `yaml:"metrics"`
	}
	if err := yaml.Unmarshal(data, &legacy); err != nil || legacy.Metrics == nil {
		return false
	}
	return legacy.Metrics.HostDisabled != nil || legacy.Metrics.ContainersDisabled != nil
}
