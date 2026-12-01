package app

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"isrvd/server/monitoring"
	"isrvd/server/service/apisix"
	"isrvd/server/service/caddy"
	"isrvd/server/service/swarm"
)

func (app *App) defineMonitorRoutes() []Route {
	return []Route{
		{Method: "GET", Path: "/monitor/apisix", Handler: app.monitorApisixInspect, Module: "monitor", Label: "查询 APISIX 监控"},
		{Method: "GET", Path: "/monitor/caddy", Handler: app.monitorCaddyInspect, Module: "monitor", Label: "查询 Caddy 监控"},
		{Method: "GET", Path: "/monitor/swarm", Handler: app.monitorSwarmInspect, Module: "monitor", Label: "查询 Swarm 监控", AvailabilityModule: "docker"},
	}
}

func (app *App) monitorApisixInspect(c *gin.Context) {
	var query struct {
		Since int64 `form:"since" binding:"min=0"` // 时间窗口（秒），0 只读取最新缓存
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	var result *apisix.MonitorResult
	var err error
	result, err = app.apisixMonitor.Inspect(c.Request.Context(), query.Since)
	if errors.Is(err, monitoring.ErrUnavailable) {
		respondError(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "读取网关监控失败")
		return
	}
	respondSuccess(c, "查询成功", result)
}

func (app *App) monitorCaddyInspect(c *gin.Context) {
	var query struct {
		Since int64 `form:"since" binding:"min=0"` // 时间窗口（秒），0 只读取最新缓存
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	var result *caddy.MonitorResult
	var err error
	result, err = app.caddyMonitor.Inspect(c.Request.Context(), query.Since)
	if errors.Is(err, monitoring.ErrUnavailable) {
		respondError(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "读取网关监控失败")
		return
	}
	respondSuccess(c, "查询成功", result)
}

func (app *App) monitorSwarmInspect(c *gin.Context) {
	var query struct {
		Since int64 `form:"since" binding:"oneof=0 300 3600 21600"` // 时间窗口（秒），0 只读最新采样
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	var result *swarm.SwarmResourcesResult
	var err error
	result, err = app.swarmMonitor.Inspect(c.Request.Context(), query.Since)
	if errors.Is(err, monitoring.ErrUnavailable) {
		respondError(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "获取监控数据失败")
		return
	}
	respondSuccess(c, "查询成功", result)
}
