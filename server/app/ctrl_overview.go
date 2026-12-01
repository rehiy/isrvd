package app

import (
	"net/http"
	"strconv"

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
		{Method: "GET", Path: "/overview/monitor", Handler: app.overviewMonitor, Module: "overview", Label: "获取监控数据"},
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
	ctx := c.Request.Context()
	username := c.GetString("username")

	resp := &BootstrapResponse{
		Auth: app.accountSvc.AuthInfo(username),
	}

	if username != "" {
		snapshot := config.Current()
		resp.Config = &BootstrapConfig{
			Title:          snapshot.Server.Title,
			MaxUploadSize:  snapshot.Server.MaxUploadSize,
			MaxEditSize:    helper.MaxEditableFileBytes,
			MarketplaceURL: snapshot.Marketplace.URL,
			OpenAPIEnabled: snapshot.Server.OpenAPI,
			Links:          snapshot.Links,
		}
		resp.Probe = app.overviewSvc.Probe(ctx, app.availability.Load().probes)
		resp.Probe.ApisixMonitor = app.apisixMonitor != nil && app.apisixMonitor.Configured()
		resp.Probe.CaddyMonitor = app.caddyMonitor != nil && app.caddyMonitor.Configured()
	}

	respondSuccess(c, "ok", resp)
}

func (app *App) overviewVersion(c *gin.Context) {
	if c.Query("current") == "1" {
		respondSuccess(c, "ok", &overview.VersionInfo{Current: config.Version})
		return
	}
	respondSuccess(c, "ok", app.overviewSvc.CheckVersion(c.Request.Context()))
}

func (app *App) overviewUpgrade(c *gin.Context) {
	if err := app.overviewSvc.StartSelfUpgrade(); err != nil {
		respondError(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	respondSuccess(c, "ok", nil)
}

// overviewMonitor 返回监控数据
// 查询参数：
//   - type:  "host"（默认）、"container"（单容器）或 "containers"（后台批量样本）
//   - id:    容器 ID（type=container 时必填）
//   - name:  容器历史可选，查询同名容器重建前后的记录
//   - since: 时间窗口（秒），默认 3600；传 0 为实时模式（直接采集当前数据，不写入文件）
func (app *App) overviewMonitor(c *gin.Context) {
	if app.monitorCollector == nil {
		respondError(c, http.StatusServiceUnavailable, "监控采集器未启动")
		return
	}

	kind := c.DefaultQuery("type", "host")
	if kind == "containers" {
		if err := app.accountSvc.PermCheck(c.GetString("username"), "查询容器列表", http.MethodGet, "/api/docker/containers"); err != nil {
			respondError(c, http.StatusForbidden, err.Error())
			return
		}
		snapshot, err := app.monitorCollector.ContainerSnapshot(c.Request.Context())
		if err != nil {
			respondError(c, http.StatusInternalServerError, "获取监控数据失败")
			return
		}
		respondSuccess(c, "查询成功", snapshot)
		return
	}

	sinceStr := c.DefaultQuery("since", "3600")
	since, err := strconv.ParseInt(sinceStr, 10, 64)
	if err != nil {
		since = 3600
	}

	// since=0：实时模式
	if since == 0 {
		app.overviewMonitorRealtime(c)
		return
	}

	if since < 0 {
		since = 3600
	}

	id := ""
	if kind == "container" {
		if id = c.Query("id"); id == "" {
			respondError(c, http.StatusBadRequest, "缺少容器 ID")
			return
		}
		if name := c.Query("name"); name != "" {
			records, err := app.monitorCollector.HistoryByName(c.Request.Context(), id, name, since)
			respondResult(c, records, err)
			return
		}
	}
	records, err := app.monitorCollector.History(c.Request.Context(), id, since)
	respondResult(c, records, err)
}

// ─── 内部方法 ───

// overviewMonitorRealtime 实时模式：直接采集当前数据，不写入文件
func (app *App) overviewMonitorRealtime(c *gin.Context) {
	ctx := c.Request.Context()

	switch c.DefaultQuery("type", "host") {
	case "container":
		id := c.Query("id")
		if id == "" {
			respondError(c, http.StatusBadRequest, "缺少容器 ID")
			return
		}
		respondSuccess(c, "ok", app.monitorCollector.CollectContainerStatNow(ctx, id))
	default:
		respondSuccess(c, "ok", app.monitorCollector.CollectHostStatNow(ctx))
	}
}
