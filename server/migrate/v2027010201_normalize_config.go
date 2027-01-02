package migrate

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/rehiy/libgo/secure"

	"isrvd/pkgs/helper"
)

// v2027010201_normalize_config 初始化密钥并转换旧配置字段。
func v2027010201_normalize_config(conf map[string]any) error {
	server, ok := conf["server"].(map[string]any)
	if !ok {
		if conf["server"] != nil {
			return fmt.Errorf("server 配置必须为对象")
		}
		server = map[string]any{}
		conf["server"] = server
	}
	jwt, _ := server["jwtSecret"].(string)
	if (server["dataSecret"] == nil || server["dataSecret"] == "") && len(strings.TrimSpace(jwt)) >= 32 {
		server["dataSecret"] = jwt
	}
	for _, key := range []string{"jwtSecret", "dataSecret"} {
		value, ok := server[key].(string)
		if server[key] != nil && !ok {
			return fmt.Errorf("%s 必须为字符串", key)
		}
		if value == "" || key == "jwtSecret" && (strings.TrimSpace(value) == "" || value == "your-jwt-secret") {
			v, err := helper.RandomSecret()
			if err != nil {
				return err
			}
			server[key] = v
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
			if plain == "" || secure.IsBcrypt(plain) {
				continue
			}
			hashed, err := secure.BcryptHash(plain)
			if err != nil {
				return fmt.Errorf("迁移成员 %s 的密码: %w", user, err)
			}
			member["password"] = hashed
		}
	}
	if conf["tha"] == nil {
		if header, _ := server["proxyHeaderName"].(string); header != "" {
			conf["tha"] = map[string]any{"enabled": true, "headerName": header, "trustedCIDRs": server["proxyTrustedCIDRs"]}
		}
	}
	for _, key := range []string{"proxyHeaderName", "proxyTrustedCIDRs"} {
		delete(server, key)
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
			}
		}
	}
	delete(conf, "agent")
	if section, ok := conf["metrics"].(map[string]any); ok {
		for _, name := range []string{"host", "containers"} {
			old, current := name+"Disabled", name+"Enabled"
			if value, ok := section[old]; ok {
				if disabled, ok := value.(bool); ok && section[current] == nil {
					section[current] = !disabled
				}
				delete(section, old)
			}
		}
	}
	if notify, ok := conf["notify"].(map[string]any); ok {
		if events, ok := notify["events"].(map[string]any); ok {
			for _, rule := range []struct {
				key                string
				min, max, fallback int
			}{
				{"restartThreshold", 1, 10000, 3},
				{"restartWindow", 30, 86400, 300},
				{"certificateDays", 1, 3650, 14},
			} {
				value, err := strconv.Atoi(fmt.Sprint(events[rule.key]))
				if err == nil && value != 0 && (value < rule.min || value > rule.max) {
					events[rule.key] = rule.fallback
				}
			}
		}
	}
	return nil
}
