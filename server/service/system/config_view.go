package system

import (
	"context"
	"encoding/json"
	"net/url"

	"isrvd/server/config"
)

// ConfigView 是系统配置的只读投影；密钥和内部持久化字段不进入响应类型。
type ConfigView struct {
	Server      *ServerConfigView         `json:"server"`      // 服务配置
	Password    *config.PasswordConfig    `json:"password"`    // 密码登录配置
	Passkey     *config.PasskeyConfig     `json:"passkey"`     // Passkey 认证配置
	OIDC        *OIDCConfigView           `json:"oidc"`        // OIDC 配置
	THA         *config.THAConfig         `json:"tha"`         // 代理 Header 认证配置
	Copilot     *CopilotConfigView        `json:"copilot"`     // Copilot LLM 配置
	Notify      *NotifyConfigView         `json:"notify"`      // 告警通知配置
	Apisix      *ApisixConfigView         `json:"apisix"`      // APISIX 配置
	Caddy       *config.CaddyConfig       `json:"caddy"`       // Caddy 配置
	Docker      *DockerConfigView         `json:"docker"`      // Docker 配置
	Monitor     *config.MonitorConfig     `json:"monitor"`     // 监控配置
	Metrics     *config.MetricsConfig     `json:"metrics"`     // 本机与容器指标出口配置
	Marketplace *config.MarketplaceConfig `json:"marketplace"` // 应用市场配置
	Links       []*config.LinkConfig      `json:"links"`       // 导航链接列表
}

// ServerConfigView 是服务配置的可展示内容。
type ServerConfigView struct {
	Title          string   `json:"title"`          // 浏览器标签页标题，仅登录后展示；留空使用 iSrvd
	ListenAddr     string   `json:"listenAddr"`     // 监听地址（如 :8080）
	RootDirectory  string   `json:"rootDirectory"`  // 根目录路径
	MaxUploadSize  int64    `json:"maxUploadSize"`  // 文件上传最大大小（字节），默认 100MB
	AllowedOrigins []string `json:"allowedOrigins"` // 允许的 Origin 列表，支持通配符 *
	JWTExpiration  int64    `json:"jwtExpiration"`  // JWT 过期时间（秒），默认 86400
	OpenAPI        bool     `json:"openapi"`        // 是否对外提供 OpenAPI 文档（/openapi/），默认关闭
	Debug          bool     `json:"debug"`          // 是否启用调试模式
}

// OIDCConfigView 是 OIDC 配置的可展示内容，不含密钥原文。
type OIDCConfigView struct {
	Enabled       bool     `json:"enabled"`       // 是否启用 OIDC 登录
	IssuerURL     string   `json:"issuerUrl"`     // OIDC 提供者 Issuer 地址
	ClientID      string   `json:"clientId"`      // OIDC 客户端 ID
	RedirectURL   string   `json:"redirectUrl"`   // 回调地址
	UsernameClaim string   `json:"usernameClaim"` // 从哪个 claim 提取用户名（如 sub、email、preferred_username）
	Scopes        []string `json:"scopes"`        // 请求的 Scope 列表
	LoginLabel    string   `json:"loginLabel"`    // OIDC 登录按钮自定义名称，留空时使用默认文案
}

// CopilotConfigView 是 AI 助手配置的可展示内容，不含密钥原文。
type CopilotConfigView struct {
	Model   string `json:"model"`   // 模型名称
	BaseURL string `json:"baseUrl"` // LLM API 基础地址（OpenAI 兼容）
}

// ApisixConfigView 是 APISIX 配置的可展示内容，不含密钥原文。
type ApisixConfigView struct {
	AdminURL   string `json:"adminUrl"`             // APISIX Admin API 地址
	MetricsURL string `json:"metricsUrl,omitempty"` // 指标地址；含凭据时显示 ******
}

// DockerConfigView 是 Docker 配置的可展示内容。
type DockerConfigView struct {
	Host          string                `json:"host"`                 // Docker 连接地址
	TLS           *DockerTLSConfigView  `json:"tls,omitempty"`        // 远程 daemon 的 TLS 连接参数
	ContainerRoot string                `json:"containerRoot"`        // 容器数据根目录
	Registries    []*DockerRegistryView `json:"registries,omitempty"` // 镜像仓库配置列表
}

// DockerTLSConfigView 是 Docker TLS 配置的可展示内容，不含客户端私钥。
type DockerTLSConfigView struct {
	Enabled    bool   `json:"enabled"`    // 是否启用 TLS（Host 必须为 tcp:// 地址）
	SkipVerify bool   `json:"skipVerify"` // 不校验服务端证书，仅用于测试环境
	CA         string `json:"ca"`         // 校验服务端证书的 CA（PEM）；留空使用系统根证书
	Cert       string `json:"cert"`       // 客户端证书（PEM）
}

// DockerRegistryView 是镜像仓库的可展示内容，不含密码原文。
type DockerRegistryView struct {
	Name        string `json:"name"`        // 仓库名称（用于显示）
	Description string `json:"description"` // 仓库描述（可选）
	URL         string `json:"url"`         // 仓库地址
	Username    string `json:"username"`    // 用户名（可选）
}

// NotifyConfigView 是通知配置的可展示内容。
type NotifyConfigView struct {
	Webhooks []*WebhookConfigView     `json:"webhooks"` // Webhook 通道列表
	Rules    []*config.AlertRule      `json:"rules"`    // 资源告警规则
	Events   *config.FaultAlertConfig `json:"events"`   // 应用故障告警配置
}

// WebhookConfigView 是 Webhook 通道的可展示内容。
type WebhookConfigView struct {
	Name     string `json:"name"`     // 通道名称
	URL      string `json:"url"`      // 接收地址（现有表单支持编辑完整地址）
	Template string `json:"template"` // 请求体模板，留空则发送通用 JSON
}

// ConfigAll 返回运行中配置的公开投影。
func ConfigAll() (*ConfigView, error) {
	return projectConfig(config.Current(), config.IsAgent())
}

// StoredConfigView 包含已保存配置和可用于判断是否生效的版本。
type StoredConfigView struct {
	Config          *ConfigView `json:"config"`
	SavedRevision   string      `json:"savedRevision"`
	RunningRevision string      `json:"runningRevision"`
}

// ConfigStored 返回脱敏后的持久化配置视图及保存/运行版本，用于判断是否需要重载。
func ConfigStored(ctx context.Context) (*StoredConfigView, error) {
	saved, running, err := config.StoredAndRunning(ctx)
	if err != nil || saved == nil {
		return nil, err
	}
	view, err := projectConfig(saved, config.IsAgent())
	if err != nil {
		return nil, err
	}
	return &StoredConfigView{Config: view, SavedRevision: saved.Revision(), RunningRevision: running.Revision()}, nil
}

// ─── 辅助函数 ───

// projectConfig 将配置快照转换为接口视图，不返回敏感信息。
func projectConfig(snapshot *config.Snapshot, agent bool) (*ConfigView, error) {
	view := ConfigView{
		Docker:      projectDocker(snapshot.Docker),
		Notify:      projectNotify(snapshot.Notify),
		Caddy:       snapshot.Caddy,
		Monitor:     snapshot.Monitor,
		Metrics:     snapshot.Metrics,
		Marketplace: snapshot.Marketplace,
		Links:       snapshot.Links,
	}
	if value := snapshot.Server; value != nil {
		view.Server = &ServerConfigView{
			Title: value.Title, ListenAddr: value.ListenAddr, RootDirectory: value.RootDirectory,
			MaxUploadSize: value.MaxUploadSize, AllowedOrigins: value.AllowedOrigins, JWTExpiration: value.JWTExpiration,
			OpenAPI: value.OpenAPI, Debug: value.Debug,
		}
	}
	if value := snapshot.Copilot; value != nil {
		view.Copilot = &CopilotConfigView{Model: value.Model, BaseURL: value.BaseURL}
	}
	if value := snapshot.Apisix; value != nil {
		view.Apisix = &ApisixConfigView{AdminURL: value.AdminURL, MetricsURL: metricsURLRedact(value.MetricsURL)}
	}
	if !agent {
		view.Password, view.Passkey, view.THA = snapshot.Password, snapshot.Passkey, snapshot.THA
		if value := snapshot.OIDC; value != nil {
			view.OIDC = &OIDCConfigView{
				Enabled: value.Enabled, IssuerURL: value.IssuerURL, ClientID: value.ClientID, RedirectURL: value.RedirectURL,
				UsernameClaim: value.UsernameClaim, Scopes: value.Scopes, LoginLabel: value.LoginLabel,
			}
		}
	}

	// 只复制允许输出的投影，避免调用方修改运行快照，且不将持久化密钥序列化到临时缓冲区。
	data, err := json.Marshal(view)
	if err != nil {
		return nil, err
	}
	var detached ConfigView
	if err := json.Unmarshal(data, &detached); err != nil {
		return nil, err
	}
	return &detached, nil
}

// projectDocker 转换 Docker 配置视图，不返回仓库密码。
func projectDocker(value *config.DockerConfig) *DockerConfigView {
	if value == nil {
		return nil
	}
	view := &DockerConfigView{Host: value.Host, ContainerRoot: value.ContainerRoot}
	if value.TLS != nil {
		view.TLS = &DockerTLSConfigView{Enabled: value.TLS.Enabled, SkipVerify: value.TLS.SkipVerify, CA: value.TLS.CA, Cert: value.TLS.Cert}
	}
	if len(value.Registries) > 0 {
		view.Registries = make([]*DockerRegistryView, len(value.Registries))
		for i, registry := range value.Registries {
			if registry != nil {
				view.Registries[i] = &DockerRegistryView{Name: registry.Name, Description: registry.Description, URL: registry.URL, Username: registry.Username}
			}
		}
	}
	return view
}

// projectNotify 转换通知配置视图。
func projectNotify(value *config.NotifyConfig) *NotifyConfigView {
	if value == nil {
		return nil
	}
	view := &NotifyConfigView{Rules: value.Rules, Events: value.Events}
	if value.Webhooks != nil {
		view.Webhooks = make([]*WebhookConfigView, len(value.Webhooks))
		for i, webhook := range value.Webhooks {
			if webhook != nil {
				view.Webhooks[i] = &WebhookConfigView{Name: webhook.Name, URL: webhook.URL, Template: webhook.Template}
			}
		}
	}
	return view
}

// metricsURLRedact 将可能含凭据的指标地址整体脱敏，解析失败时也不返回原文。
func metricsURLRedact(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return redactedMetricsURL
	}
	return rawURL
}
