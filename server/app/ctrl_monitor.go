package app

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"isrvd/server/service/monitor"
)

func (app *App) defineMonitorRoutes() []Route {
	return []Route{
		{Method: "GET", Path: "/monitor/apisix", Handler: app.monitorApisixInspect, Module: "monitor", Label: "查询 APISIX 监控"},
		{Method: "GET", Path: "/monitor/caddy", Handler: app.monitorCaddyInspect, Module: "monitor", Label: "查询 Caddy 监控"},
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
	var result *monitor.ApisixMonitorResult
	var err error
	result, err = app.monitorCollector.ApisixMonitor(c.Request.Context(), query.Since)
	if errors.Is(err, monitor.ErrMonitorUnavailable) {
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
	var result *monitor.CaddyMonitorResult
	var err error
	result, err = app.monitorCollector.CaddyMonitor(c.Request.Context(), query.Since)
	if errors.Is(err, monitor.ErrMonitorUnavailable) {
		respondError(c, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "读取网关监控失败")
		return
	}
	respondSuccess(c, "查询成功", result)
}
