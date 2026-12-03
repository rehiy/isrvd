package app

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"isrvd/server/config"
	"isrvd/server/service/node"
	"isrvd/server/service/system"
)

// defineSystemRoutes 定义 System 模块路由（系统配置 + 审计日志）
func (app *App) defineSystemRoutes() []Route {
	return []Route{
		// 系统配置
		{Method: "GET", Path: "/system/config", Handler: func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			if c.Query("stored") == "true" {
				saved, err := system.ConfigStored()
				if saved != nil || err != nil {
					respondResultMsg(c, "ok", saved, err)
					return
				}
			}
			result, err := system.ConfigAll()
			respondResultMsg(c, "ok", result, err)
		}, Module: "system", Label: "获取系统配置"},
		{Method: "PUT", Path: "/system/config", Handler: app.systemConfigUpdate, Module: "system", Label: "保存系统配置"},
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
	var validateRoot func(string) error
	if app.nodes != nil {
		validateRoot = node.ValidateRoot
	}
	revision, err := system.ConfigUpdate(req, validateRoot)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, config.ErrRevisionConflict):
			respondErrorPayload(c, http.StatusConflict, err.Error(), map[string]string{"code": "revision_conflict"})
			return
		case errors.Is(err, config.ErrReloadPending):
			status = http.StatusConflict
		case errors.Is(err, config.ErrInvalidNotifyConfig), errors.Is(err, config.ErrInvalidClusterConfig), errors.Is(err, node.ErrInvalidStore):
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
