package apisix

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/rehiy/libgo/strutil"
)

// sensitiveFields 各 auth 插件中需要脱敏/还原的敏感字段名
var sensitiveFields = []string{
	// key-auth
	"key",
	// basic-auth
	"username", "password",
	// jwt-auth
	"secret", "public_key",
	// hmac-auth
	"key_id", "secret_key",
}

// Consumer Apisix Consumer 信息
type Consumer struct {
	Username   string         `json:"username"`          // Consumer 用户名（唯一标识）
	Desc       string         `json:"desc"`              // Consumer 描述
	Plugins    map[string]any `json:"plugins,omitempty"` // 插件配置（如 key-auth、jwt-auth 等认证插件）
	CreateTime int64          `json:"create_time"`       // 创建时间（Unix 时间戳，只读）
	UpdateTime int64          `json:"update_time"`       // 更新时间（Unix 时间戳，只读）
}

// ConsumerList 获取所有 Consumer 列表
func (c *Client) ConsumerList(ctx context.Context) ([]Consumer, error) {
	result, err := c.requestResourceList[Consumer](ctx, "/consumers", "解析 Consumer 列表失败")
	if err != nil {
		return nil, err
	}
	for _, consumer := range result {
		maskConsumerPlugins(consumer.Plugins)
	}
	return result, nil
}

// ConsumerRaw 获取指定 Consumer 的完整（未脱敏）数据
func (c *Client) ConsumerRaw(ctx context.Context, username string) (*Consumer, error) {
	return c.requestResource[Consumer](ctx, http.MethodGet, "/consumers/"+url.PathEscape(username), nil, "解析 Consumer 失败")
}

// ConsumerUpdate 更新 Consumer，支持传入完整 plugins，
// 对于脱敏字段（含 ****** 的 key/password）自动替换为原始值
func (c *Client) ConsumerUpdate(ctx context.Context, username, desc string, plugins map[string]any) error {
	raw, err := c.ConsumerRaw(ctx, username)
	if err != nil {
		return err
	}
	// 用原始值替换脱敏字段
	if raw.Plugins != nil && plugins != nil {
		unmaskPlugins(plugins, raw.Plugins)
	}
	body := map[string]any{
		"username": username,
		"desc":     desc,
		"plugins":  plugins,
	}
	_, err = c.doRequest(ctx, http.MethodPut, "/consumers/"+url.PathEscape(username), body)
	return err
}

// ConsumerCreate 创建 Consumer，支持传入完整 plugins。
// 仅在上游确认账号不存在（404）时才写入，已存在返回 ErrConsumerExists，不覆盖既有凭据；
// 读取失败（403/5xx 等）不降级为写入。APISIX PUT 本身为 upsert，调用方需在同一服务实例内按账号串行化。
// 若 plugins 为空，自动生成 32 位随机 key 的 key-auth；返回值中的敏感字段已脱敏。
func (c *Client) ConsumerCreate(ctx context.Context, username, desc string, plugins map[string]any) (*Consumer, error) {
	if _, err := c.consumerKeyValue(ctx, username); err == nil {
		return nil, ErrConsumerExists
	} else if !errors.Is(err, ErrConsumerNotFound) {
		return nil, err
	}
	if len(plugins) == 0 {
		apiKey := strutil.Rand(32)
		plugins = map[string]any{
			"key-auth": map[string]any{"key": apiKey},
		}
	}
	body := map[string]any{
		"username": username,
		"desc":     desc,
		"plugins":  plugins,
	}
	_, err := c.doRequest(ctx, http.MethodPut, "/consumers/"+url.PathEscape(username), body)
	if err != nil {
		return nil, err
	}
	maskConsumerPlugins(plugins)
	return &Consumer{Username: username, Desc: desc, Plugins: plugins}, nil
}

// ConsumerDelete 删除指定 Consumer
func (c *Client) ConsumerDelete(ctx context.Context, username string) error {
	_, err := c.doRequest(ctx, http.MethodDelete, "/consumers/"+url.PathEscape(username), nil)
	return err
}

// ─── 辅助函数 ───

// unmaskPlugins 将 plugins 中的脱敏值（包含 ******）替换为原始值
func unmaskPlugins(plugins, rawPlugins map[string]any) {
	for pluginName, plugin := range plugins {
		p, ok := plugin.(map[string]any)
		if !ok {
			continue
		}
		rawPlugin, ok := rawPlugins[pluginName]
		if !ok {
			continue
		}
		rawP, ok := rawPlugin.(map[string]any)
		if !ok {
			continue
		}
		for _, field := range sensitiveFields {
			val, ok := p[field].(string)
			if !ok || !strings.Contains(val, "******") {
				continue
			}
			if rawVal, ok := rawP[field].(string); ok && rawVal != "" {
				p[field] = rawVal
			}
		}
	}
}

// maskConsumerPlugins 对 plugins 中的敏感字段（key、password 等）进行脱敏：
// - 长度 > 10：保留前 5 位 + ****** + 后 3 位
// - 长度 <= 2：整体替换为 ******
// - 长度 <= 10：保留首尾各 1 位，中间替换为 ******
// 按 rune 处理，正确支持 UTF-8 多字节字符。
func maskConsumerPlugins(plugins map[string]any) {
	for _, plugin := range plugins {
		p, ok := plugin.(map[string]any)
		if !ok {
			continue
		}
		for _, field := range sensitiveFields {
			s, ok := p[field].(string)
			if !ok || len(s) == 0 {
				continue
			}
			runes := []rune(s)
			n := len(runes)
			if n > 10 {
				p[field] = string(runes[:5]) + "******" + string(runes[n-3:])
			} else if n > 2 {
				p[field] = string(runes[:1]) + "******" + string(runes[n-1:])
			} else {
				p[field] = "******"
			}
		}
	}
}
