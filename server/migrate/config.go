// Package migrate 提供历史配置格式及业务数据的迁移。
package migrate

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/rehiy/libgo/logman"
	"github.com/rehiy/libgo/secure"

	"isrvd/pkgs/cstore"
	"isrvd/pkgs/helper"
)

// dataSecret 沿用旧版 JWT 密钥作为持久化加密密钥。
func dataSecret(jwtSecret, dataSecret string) string {
	if dataSecret == "" && len(strings.TrimSpace(jwtSecret)) >= 32 {
		return jwtSecret
	}
	return dataSecret
}

// password 将明文密码转换为 bcrypt 哈希。
func password(username, password string) (string, bool) {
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

// Config 在启动阶段校验并条件保存最新配置文档。
func Config(ctx context.Context, store cstore.Store, key string, version int, validate func([]byte) error) (*cstore.Document, error) {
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
	current, err := configBytes(data, version)
	if err != nil {
		return nil, err
	}
	if err := validate(current); err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, current) {
		if err := doc.Set(ctx, current); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

func configBytes(data []byte, latest int) ([]byte, error) {
	if data == nil {
		return nil, nil
	}
	var conf map[string]any
	if err := yaml.Unmarshal(data, &conf); err != nil {
		return nil, err
	}
	if conf == nil {
		conf = map[string]any{}
	}
	changed := false
	var version struct {
		Schema struct {
			Version int `yaml:"version"`
		} `yaml:"schema"`
	}
	if err := yaml.Unmarshal(data, &version); err != nil {
		return nil, err
	}
	if version.Schema.Version > latest {
		return nil, fmt.Errorf("配置格式版本 %d 高于当前版本 %d", version.Schema.Version, latest)
	}
	if version.Schema.Version != latest {
		logman.Info("配置格式版本已更新", "from", version.Schema.Version, "to", latest)
		conf["schema"] = map[string]any{"version": latest}
		changed = true
	}
	server, ok := conf["server"].(map[string]any)
	if !ok {
		if conf["server"] != nil {
			return nil, fmt.Errorf("server 配置必须为对象")
		}
		server = map[string]any{}
		conf["server"] = server
	}
	jwt, _ := server["jwtSecret"].(string)
	secret, _ := server["dataSecret"].(string)
	if v := dataSecret(jwt, secret); v != secret {
		server["dataSecret"] = v
		changed = true
	}
	for _, key := range []string{"jwtSecret", "dataSecret"} {
		value, _ := server[key].(string)
		if server[key] != nil {
			if _, ok := server[key].(string); !ok {
				return nil, fmt.Errorf("%s 必须为字符串", key)
			}
		}
		if value == "" || key == "jwtSecret" && (strings.TrimSpace(value) == "" || value == "your-jwt-secret") {
			v, err := helper.RandomSecret()
			if err != nil {
				return nil, err
			}
			server[key] = v
			changed = true
		}
	}
	if members, ok := conf["members"].([]any); ok {
		for _, item := range members {
			member, ok := item.(map[string]any)
			if !ok {
				continue
			}
			user, _ := member["username"].(string)
			plain, _ := member["password"].(string)
			if hashed, ok := password(user, plain); ok {
				member["password"] = hashed
				changed = true
			}
		}
	}
	if conf["tha"] == nil {
		if header, _ := server["proxyHeaderName"].(string); header != "" {
			conf["tha"] = map[string]any{"enabled": true, "headerName": header, "trustedCIDRs": server["proxyTrustedCIDRs"]}
			changed = true
		}
	}
	for _, key := range []string{"proxyHeaderName", "proxyTrustedCIDRs"} {
		if _, ok := server[key]; ok {
			delete(server, key)
			changed = true
		}
	}
	if conf["copilot"] == nil {
		if agent, ok := conf["agent"].(map[string]any); ok {
			section := map[string]any{}
			for _, key := range []string{"model", "baseUrl", "apiKey"} {
				if value, ok := agent[key].(string); ok && value != "" {
					section[key] = value
				}
			}
			if len(section) > 0 {
				conf["copilot"] = section
				changed = true
			}
		}
	}
	if _, ok := conf["agent"]; ok {
		delete(conf, "agent")
		changed = true
	}
	if section, ok := conf["metrics"].(map[string]any); ok {
		for _, name := range []string{"host", "containers"} {
			old, current := name+"Disabled", name+"Enabled"
			if value, ok := section[old]; ok {
				if disabled, ok := value.(bool); ok && section[current] == nil {
					section[current] = !disabled
				}
				delete(section, old)
				changed = true
			}
		}
	}
	if notify, ok := conf["notify"].(map[string]any); ok {
		if events, ok := notify["events"].(map[string]any); ok {
			for _, rule := range []struct {
				key string
				min, max, fallback int
			}{
				{"restartThreshold", 1, 10000, 3},
				{"restartWindow", 30, 86400, 300},
				{"certificateDays", 1, 3650, 14},
			} {
				value, err := strconv.Atoi(fmt.Sprint(events[rule.key]))
				if err == nil && value != 0 && (value < rule.min || value > rule.max) {
					events[rule.key] = rule.fallback
					changed = true
				}
			}
		}
	}
	if !changed {
		return data, nil
	}
	return yaml.Marshal(conf)
}
