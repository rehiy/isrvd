package app

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/notify"
	"isrvd/server/service/system"
)

// defineSystemRoutes 定义 System 模块路由（系统配置 + 审计日志）
func (app *App) defineSystemRoutes() []Route {
	return []Route{
		// 系统配置
		{Method: "GET", Path: "/system/config", Handler: func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			if c.Query("stored") == "true" {
				saved, err := app.configSvc.ConfigStored()
				if saved != nil || err != nil {
					respondResultMsg(c, "ok", saved, err)
					return
				}
			}
			result, err := app.configSvc.ConfigAll()
			respondResultMsg(c, "ok", result, err)
		}, Module: "system", Label: "获取系统配置"},
		{Method: "PUT", Path: "/system/config", Handler: app.systemConfigUpdate, Module: "system", Label: "保存系统配置"},
		{Method: "GET", Path: "/system/alerts", Handler: app.systemAlertList, Module: "system", Label: "查询告警记录"},
		{Method: "POST", Path: "/system/alerts/:id/:action", Handler: app.systemAlertAction, Module: "system", Label: "处理告警记录"},
		// 审计日志
		{Method: "GET", Path: "/system/audit/logs", Handler: app.systemAuditLogList, Module: "system", Label: "查询操作审计日志"},
	}
}

func (app *App) systemConfigUpdate(c *gin.Context) {
	var req system.ConfigPatch
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	revision, err := app.configSvc.ConfigUpdate(req)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, config.ErrRevisionConflict):
			respondErrorPayload(c, http.StatusConflict, err.Error(), map[string]string{"code": "revision_conflict"})
			return
		case errors.Is(err, config.ErrReloadPending):
			status = http.StatusConflict
		case errors.Is(err, config.ErrInvalidNotifyConfig), errors.Is(err, config.ErrInvalidClusterConfig), errors.Is(err, config.ErrInvalidPortMapConfig):
			status = http.StatusBadRequest
		}
		respondError(c, status, err.Error())
		return
	}
	respondSuccess(c, "配置已保存，部分设置需重启生效", system.ConfigSaveResult{Revision: revision})
}

// systemAuditLogList 获取操作审计日志
func (app *App) systemAuditLogList(c *gin.Context) {
	username := c.Query("username")
	limit := 100
	if l, err := strconv.Atoi(c.DefaultQuery("limit", "100")); err == nil && l > 0 {
		limit = l
	}
	logs := app.auditSvc.LogList(username, limit)
	respondSuccess(c, "ok", logs)
}

func (app *App) systemAlertList(c *gin.Context) {
	state := c.Query("state")
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if err != nil || limit <= 0 {
		limit = 100
	}
	var logs []notify.AlertRecord
	logs, err = notify.AlertList(state, limit)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "读取告警记录失败")
		return
	}
	c.Header("Cache-Control", "no-store")
	respondSuccess(c, "ok", logs)
}

func (app *App) systemAlertAction(c *gin.Context) {
	err := notify.AlertAction(c.Param("id"), c.Param("action"), c.GetString("username"))
	switch {
	case errors.Is(err, notify.ErrAlertNotFound):
		respondError(c, http.StatusNotFound, "告警记录不存在")
	case errors.Is(err, notify.ErrAlertAction):
		respondError(c, http.StatusBadRequest, "告警操作无效")
	case err != nil:
		respondError(c, http.StatusInternalServerError, "保存告警记录失败")
	default:
		respondSuccess(c, "ok", nil)
	}
}
