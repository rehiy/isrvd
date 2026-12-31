package app

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"isrvd/pkgs/helper"
	"isrvd/server/config"
	"isrvd/server/service/account"
	"isrvd/server/service/overview"
)

// defineOverviewRoutes 定义 Overview 模块路由
func (app *App) defineOverviewRoutes() []Route {
	return []Route{
		{Method: "GET", Path: "/overview/bootstrap", Handler: app.overviewBootstrap, Module: "overview", Label: "获取启动数据", Access: AccessAnon},
		{Method: "GET", Path: "/overview/version", Handler: app.overviewVersion, Module: "overview", Label: "获取版本信息"},
		{Method: "POST", Path: "/overview/upgrade", Handler: app.overviewUpgrade, Module: "overview", Label: "升级程序至最新版本"},
	}
}

// BootstrapConfig 启动所需的最小系统配置
type BootstrapConfig struct {
	Title          string               `json:"title"`
	MaxUploadSize  int64                `json:"maxUploadSize"`
	MaxEditSize    int64                `json:"maxEditSize"`
	MarketplaceURL string               `json:"marketplaceUrl"`
	OpenAPIEnabled bool                 `json:"openapiEnabled"`
	Links          []*config.LinkConfig `json:"links"`
}

// BootstrapResponse 前端启动所需的聚合数据
type BootstrapResponse struct {
	Auth   *account.AuthInfoResponse `json:"auth"`             // 认证信息
	Probe  *overview.ProbeResponse   `json:"probe,omitempty"`  // 服务探活结果
	Config *BootstrapConfig          `json:"config,omitempty"` // 系统配置
}

// overviewBootstrap 聚合启动所需数据：auth + probe + config
func (app *App) overviewBootstrap(c *gin.Context) {
	resp := &BootstrapResponse{}
	app.fillBootstrap(c.Request.Context(), c.GetString("username"), true, resp)
	respondSuccess(c, "ok", resp)
}

// overviewVersion 获取版本信息
func (app *App) overviewVersion(c *gin.Context) {
	if c.Query("current") == "1" {
		respondSuccess(c, "ok", &overview.VersionInfo{Current: config.Version})
		return
	}
	respondSuccess(c, "ok", app.overviewSvc.CheckVersion(c.Request.Context()))
}

// overviewUpgrade 升级程序至最新版本
func (app *App) overviewUpgrade(c *gin.Context) {
	if err := app.overviewSvc.SelfUpgradeStart(); err != nil {
		respondError(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	respondSuccess(c, "ok", nil)
}

// fillBootstrap 填充前端启动数据；未登录时只返回认证信息，probeLocal 控制是否探测本机服务。
func (app *App) fillBootstrap(ctx context.Context, username string, probeLocal bool, resp *BootstrapResponse) {
	resp.Auth = app.accountSvc.AuthInfo(username)
	if username == "" {
		return
	}
	snapshot := config.Current()
	resp.Config = &BootstrapConfig{
		Title:          snapshot.Server.Title,
		MaxUploadSize:  snapshot.Server.MaxUploadSize,
		MaxEditSize:    helper.MaxEditableFileBytes,
		MarketplaceURL: snapshot.Marketplace.URL,
		OpenAPIEnabled: snapshot.Server.OpenAPI,
		Links:          snapshot.Links,
	}
	probes := app.availability.Load().probes
	resp.Probe = &overview.ProbeResponse{}
	if probeLocal {
		resp.Probe = app.overviewSvc.Probe(ctx, probes)
		_, composeReady := probes["compose"]
		resp.Probe.Compose = composeReady && resp.Probe.Docker
		resp.Probe.ApisixMonitor = app.apisixMonitor != nil && app.apisixMonitor.Configured()
		resp.Probe.CaddyMonitor = app.caddyMonitor != nil && app.caddyMonitor.Configured()
	}
	resp.Probe.Node = app.options.NodeManagement
	resp.Probe.Copilot = snapshot.Copilot.BaseURL != "" && snapshot.Copilot.APIKey != ""
}
